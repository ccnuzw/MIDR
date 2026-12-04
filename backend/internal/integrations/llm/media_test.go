package llm

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"midr/backend/internal/domain"
)

func TestMediaProtocols(t *testing.T) {
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	audio := bytes.Repeat(append([]byte{0xff, 0xfb, 0x90, 0x00}, make([]byte, 413)...), 3)
	for _, fixture := range []struct {
		adapter string
		model   string
		path    string
		mime    string
		body    string
		result  string
	}{
		{OpenAIImage, "gpt-image-fixture", "/v1/images/generations", "image/png", `{"model":"gpt-image-fixture","n":1,"prompt":"fixture"}`, `{"data":[{"b64_json":"BASE64"}]}`},
		{OpenAIImage, "dall-e-3", "/v1/images/generations", "image/png", `{"model":"dall-e-3","n":1,"prompt":"fixture","response_format":"url"}`, `{"data":[{"url":"ORIGIN/picture?token=synthetic"}]}`},
		{AgnesImage, "fixture", "/v1/images/generations", "image/png", `{"model":"fixture","prompt":"fixture","extra_body":{"response_format":"url"}}`, `{"data":[{"url":"ORIGIN/picture"}]}`},
		{DoubaoImage, "fixture", "/api/v3/images/generations", "image/png", `{"model":"fixture","prompt":"fixture","response_format":"url","watermark":false}`, `{"data":[{"error":{"message":"synthetic"}},{"url":"ORIGIN/picture"}]}`},
		{ChatImage, "fixture", "/v1/chat/completions", "image/png", `{"model":"fixture","messages":[{"role":"user","content":"fixture"}],"stream":false}`, `{"choices":[{"message":{"images":[{"image_url":{"url":"ORIGIN/picture"}}]}}]}`},
		{DoubaoAudio, "fixture", "/api/v3/tts/create", "audio/mpeg", `{"model":"fixture","text_prompt":"fixture","audio_config":{"format":"mp3"}}`, `{"code":20000000,"url":"ORIGIN/audio"}`},
	} {
		t.Run(fixture.adapter+"/"+fixture.model, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				if request.Method == http.MethodGet {
					if request.Header.Get("Authorization") != "" || request.Header.Get("X-Api-Key") != "" || request.Header.Get("Cookie") != "" {
						t.Error("result download forwarded credentials")
					}
					if request.URL.Path == "/audio" {
						_, _ = writer.Write(audio)
					} else {
						_, _ = writer.Write(picture.Bytes())
					}
					return
				}
				var body any
				if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				var expected any
				_ = json.Unmarshal([]byte(fixture.body), &expected)
				encoded, _ := json.Marshal(body)
				want, _ := json.Marshal(expected)
				authorization, apiKey := "Bearer fixture-key", ""
				if fixture.adapter == DoubaoAudio {
					authorization, apiKey = "", "fixture-key"
				}
				if request.URL.Path != fixture.path || request.Header.Get("Authorization") != authorization || request.Header.Get("X-Api-Key") != apiKey || !bytes.Equal(encoded, want) {
					t.Errorf("unexpected request %s %s", request.URL.Path, encoded)
				}
				result := bytes.ReplaceAll([]byte(fixture.result), []byte("ORIGIN"), []byte("http://"+request.Host))
				result = bytes.ReplaceAll(result, []byte("BASE64"), []byte(base64.StdEncoding.EncodeToString(picture.Bytes())))
				_, _ = writer.Write(result)
			}))
			defer upstream.Close()
			registry, snapshot := protocolFixture(t, fixture.adapter, upstream.URL+fixture.path, 2000)
			if err := registry.ConfigureMediaOrigins(map[string]string{"fixture": upstream.URL}); err != nil {
				t.Fatal(err)
			}
			snapshot.UpstreamModel = fixture.model
			result, err := registry.GenerateMedia(t.Context(), snapshot, "fixture")
			if err != nil || result.MIME != fixture.mime || len(result.Bytes) == 0 {
				t.Fatalf("media type %q, length %d, error %v", result.MIME, len(result.Bytes), err)
			}
		})
	}
}

func TestMediaFailures(t *testing.T) {
	for _, fixture := range []struct {
		name string
		want error
	}{
		{"rate", domain.ErrUpstreamRateLimited}, {"timeout", domain.ErrUpstreamTimeout}, {"download-timeout", domain.ErrUpstreamTimeout},
		{"reject", domain.ErrUpstreamRejected}, {"redirect", domain.ErrUpstreamRejected}, {"bad-bytes", domain.ErrUpstreamInvalidResponse},
		{"oversize", domain.ErrUpstreamInvalidResponse}, {"unapproved", domain.ErrUpstreamInvalidResponse}, {"invalid-json", domain.ErrUpstreamInvalidResponse},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				if request.Method == http.MethodGet {
					switch fixture.name {
					case "redirect":
						http.Redirect(writer, request, "http://127.0.0.1:1/private", http.StatusFound)
					case "oversize":
						writer.Header().Set("Content-Length", "8388609")
						writer.WriteHeader(http.StatusOK)
					case "download-timeout":
						<-request.Context().Done()
					default:
						_, _ = writer.Write([]byte("not a picture"))
					}
					return
				}
				switch fixture.name {
				case "rate":
					http.Error(writer, "fixture-key", 429)
				case "reject":
					http.Error(writer, "fixture-key", 401)
				case "timeout":
					select {
					case <-request.Context().Done():
					case <-time.After(time.Second):
					}
				case "unapproved":
					_, _ = writer.Write([]byte(`{"data":[{"url":"http://127.0.0.1:1/private"}]}`))
				case "invalid-json":
					_, _ = writer.Write([]byte(`{`))
				default:
					_ = json.NewEncoder(writer).Encode(map[string]any{"data": []map[string]string{{"url": "http://" + request.Host + "/result"}}})
				}
			}))
			defer upstream.Close()
			registry, snapshot := protocolFixture(t, OpenAIImage, upstream.URL, 130)
			if err := registry.ConfigureMediaOrigins(map[string]string{"fixture": upstream.URL}); err != nil {
				t.Fatal(err)
			}
			result, err := registry.GenerateMedia(t.Context(), snapshot, "fixture")
			if !errors.Is(err, fixture.want) || len(result.Bytes) != 0 {
				t.Fatalf("got %v, want %v", err, fixture.want)
			}
		})
	}
}

func TestMediaValidation(t *testing.T) {
	var picture bytes.Buffer
	if err := jpeg.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	if result, err := validateMedia("image", picture.Bytes()); err != nil || result.MIME != "image/jpeg" {
		t.Fatalf("JPEG validation: %s %v", result.MIME, err)
	}
	frame := append([]byte{0xff, 0xfb, 0x90, 0x00}, make([]byte, 413)...)
	tag := []byte{'I', 'D', '3', 4, 0, 0, 0, 0, 0, 1, 0}
	if result, err := validateMedia("audio", append(tag, bytes.Repeat(frame, 3)...)); err != nil || result.MIME != "audio/mpeg" {
		t.Fatalf("tagged MP3 validation: %s %v", result.MIME, err)
	}
	for _, bad := range [][]byte{frame, []byte("ID3 executable"), append(bytes.Repeat(frame, 2), 0), picture.Bytes()} {
		if _, err := validateMedia("audio", bad); !errors.Is(err, domain.ErrUpstreamInvalidResponse) {
			t.Fatalf("invalid MP3: %v", err)
		}
	}
	var large bytes.Buffer
	if err := png.Encode(&large, image.NewGray(image.Rect(0, 0, 4001, 4000))); err != nil {
		t.Fatal(err)
	}
	if _, err := validateMedia("image", large.Bytes()); !errors.Is(err, domain.ErrUpstreamInvalidResponse) {
		t.Fatalf("oversized dimensions: %v", err)
	}
}

func TestChatMediaResultLocations(t *testing.T) {
	for _, message := range []string{
		`{"images":[{"image_url":"https://assets.example/picture.png"}]}`,
		`{"images":["data:image/png;base64,TEST", "https://assets.example/picture.png"]}`,
		`{"content":["See https://guide.example/help", {"type":"image_url","image_url":{"url":"https://assets.example/picture.png"}}]}`,
		`{"content":["See https://guide.example/help or https://assets.example/picture.png"]}`,
		`{"content":"See https://guide.example/help. ![result](<https://assets.example/picture.png> \"Title\")"}`,
	} {
		_, address, err := mediaResult(ChatImage, []byte(`{"choices":[{"message":`+message+`}]}`))
		if err != nil || address != "https://assets.example/picture.png" {
			t.Fatalf("chat image URL %s, error %v, response %s", address, err, message)
		}
	}
}
