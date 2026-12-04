package llm

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"midr/backend/internal/domain"
)

const queuedVideoFixture = "\x00\x00\x00\x14ftypisom\x00\x00\x02\x00mp41\x00\x00\x00\x09moovx\x00\x00\x00\x09mdatx"

type queuedTransport func(*http.Request) (*http.Response, error)

func (transport queuedTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func TestQueuedProviderProtocols(t *testing.T) {
	type fixture struct {
		adapter, model, submit, poll, submitBody, submitted, polled string
	}
	fixtures := []fixture{
		{"agnes-video", "agnes", "/v1/videos", "/agnesapi?model_name=agnes&video_id=job", `{"mode":"text","model":"agnes","prompt":"fixture","seconds":"5","size":"720P"}`, `{"video_id":"job"}`, `{"status":"completed","url":"ORIGIN/media"}`},
		{"doubao-video", "seedance", "/api/v3/contents/generations/tasks", "/api/v3/contents/generations/tasks/job", `{"content":[{"text":"fixture","type":"text"}],"model":"seedance"}`, `{"id":"job"}`, `{"status":"succeeded","content":{"video_url":"ORIGIN/media"}}`},
		{"google", "veo", "/v1beta/models/veo:predictLongRunning", "/v1beta/models/veo/operations/job", `{"instances":[{"prompt":"fixture"}],"parameters":{"numberOfVideos":1}}`, `{"name":"models/veo/operations/job"}`, `{"name":"models/veo/operations/job","done":true,"response":{"generateVideoResponse":{"generatedVideos":[{"video":{"uri":"ORIGIN/v1beta/files/result:download?alt=media"}}]}}}`},
		{"hailuo", "MiniMax-Hailuo-02", "/v1/video_generation", "/v1/query/video_generation?task_id=job", `{"duration":6,"model":"MiniMax-Hailuo-02","prompt":"fixture","resolution":"768P"}`, `{"task_id":"job","base_resp":{"status_code":0}}`, `{"status":"Success","task_id":"job","file_id":123}`},
		{"hailuo", "MiniMax-H3", "/v2/video_generation", "/v2/query/video_generation/job", `{"content":[{"text":"fixture","type":"text"}],"duration":5,"model":"MiniMax-H3","ratio":"16:9","resolution":"768P"}`, `{"task_id":"job"}`, `{"task":{"status":"succeeded","content":{"url":"ORIGIN/media"}}}`},
		{"jimeng", "jimeng_v30_1080", "/?Action=CVSync2AsyncSubmitTask&Version=2022-08-31", "/?Action=CVSync2AsyncGetResult&Version=2022-08-31", `{"frames":121,"prompt":"fixture","req_key":"jimeng_t2v_v30_1080"}`, `{"code":10000,"data":{"task_id":"job"}}`, `{"code":10000,"data":{"status":"done","video_url":"ORIGIN/media"}}`},
		{"kling", "kling-v2-master", "/v1/videos/text2video", "/v1/videos/text2video/job", `{"aspect_ratio":"16:9","duration":"5","mode":"pro","model_name":"kling-v2-master","prompt":"fixture"}`, `{"code":0,"data":{"task_id":"job"}}`, `{"code":0,"data":{"task_status":"succeed","task_result":{"videos":[{"url":"ORIGIN/media"}]}}}`},
		{"new-api-video", "fixture", "/v1/videos", "/v1/videos/job", `{"model":"fixture","prompt":"fixture"}`, `{"task_id":"job"}`, `{"status":"completed"}`},
		{"sora", "sora-2", "/v1/videos", "/v1/videos/job", `{"model":"sora-2","prompt":"fixture"}`, `{"id":"job"}`, `{"status":"completed"}`},
		{"vertex-ai", "veo", "/v1/projects/project/locations/us-central1/publishers/google/models/veo:predictLongRunning", "/v1/projects/project/locations/us-central1/publishers/google/models/veo:fetchPredictOperation", `{"instances":[{"prompt":"fixture"}],"parameters":{"sampleCount":1}}`, `{"name":"projects/project/locations/us-central1/publishers/google/models/veo/operations/job"}`, `{"name":"projects/project/locations/us-central1/publishers/google/models/veo/operations/job","done":true,"response":{"videos":[{"mimeType":"video/mp4","bytesBase64Encoded":"VIDEO"}]}}`},
		{"vidu", "viduq1", "/ent/v2/text2video", "/ent/v2/tasks/job/creations", `{"duration":5,"model":"viduq1","movement_amplitude":"auto","prompt":"fixture","resolution":"1080p"}`, `{"task_id":"job"}`, `{"state":"success","creations":[{"url":"ORIGIN/media"}]}`},
		{"xai", "grok-imagine-video", "/v1/videos/generations", "/v1/videos/job", `{"aspect_ratio":"16:9","duration":5,"model":"grok-imagine-video","prompt":"fixture","resolution":"480p"}`, `{"request_id":"job"}`, `{"status":"done","video":{"url":"ORIGIN/media"}}`},
		{"incho", "incho_music", "/api/v1/song/generate", "/api/v1/task/query?task_id=job", `{"model":"v4.0","n":1,"prompt":"fixture","task_type":"normal"}`, `{"id":"job"}`, `{"choices":[{"status":"fail"},{"status":"done","audio_url":"ORIGIN/media"}]}`},
		{"sunoapi-music", "fixture", "/suno/submit/MUSIC", "/suno/fetch", `{"gpt_description_prompt":"fixture","make_instrumental":false,"mv":"chirp-v3-0"}`, `{"code":"success","data":"job"}`, `{"code":"success","data":[{"task_id":"job","status":"SUCCESS","data":[{"audio_url":"ORIGIN/media"},{"audio_url":"https://unsupported.test/other"}]}]}`},
		{"sunoapi-lyrics", "fixture", "/suno/submit/LYRICS", "/suno/fetch", `{"prompt":"fixture"}`, `{"code":"success","data":"job"}`, `{"code":"success","data":[{"task_id":"other","status":"SUCCESS","data":{"text":"wrong"}},{"task_id":"job","status":"SUCCESS","data":{"task_id":"job","data":[{"title":"标题","text":"第一行 <b>\n第二行"},{"text":"尾声"}]}}]}`},
	}
	for _, test := range fixtures {
		t.Run(test.adapter+"/"+test.model, func(t *testing.T) {
			credential := "fixture-credential"
			if domain.Fits(test.adapter, "jimeng", "kling") {
				credential = "fixture-access|fixture-secret"
			}
			var key *rsa.PrivateKey
			if test.adapter == "vertex-ai" {
				var err error
				key, err = rsa.GenerateKey(rand.Reader, 2048)
				if err != nil {
					t.Fatal(err)
				}
				serialized, err := x509.MarshalPKCS8PrivateKey(key)
				if err != nil {
					t.Fatal(err)
				}
				account, err := json.Marshal(map[string]string{"type": "service_account", "client_email": "fixture@example.test", "private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: serialized})), "token_uri": "https://untrusted.test"})
				if err != nil {
					t.Fatal(err)
				}
				credential = string(account)
			}
			expectedMIME, expectedAsset := "video/mp4", []byte(queuedVideoFixture)
			switch queuedMediaProtocol(test.adapter).capability {
			case "async-audio":
				frame := make([]byte, 417)
				copy(frame, []byte{0xff, 0xfb, 0x90, 0})
				expectedMIME, expectedAsset = "audio/mpeg", bytes.Repeat(frame, 2)
			case "async-lyrics":
				expectedMIME, expectedAsset = "text/plain", []byte("标题\n第一行 <b>\n第二行\n\n尾声")
			}
			address := "http://127.0.0.1:19081"
			protocol := queuedMediaProtocol(test.adapter)
			path := protocol.path
			if test.adapter == "vertex-ai" {
				path = "/v1/projects/project/locations/us-central1/publishers/google/models"
			} else if test.model == "MiniMax-H3" {
				path = "/v2/video_generation"
			}
			registry, err := New(map[string]string{"fixture": address + path}, map[string]string{"fixture": credential})
			if err != nil {
				t.Fatal(err)
			}
			if err = registry.ConfigureMediaOrigins(map[string]string{"fixture": address}); err != nil {
				t.Fatal(err)
			}
			var submits, polls, downloads, tokens int
			registry.client.Transport = queuedTransport(func(request *http.Request) (*http.Response, error) {
				response := httptest.NewRecorder()
				if request.URL.String() == vertexTokenURL && key != nil {
					tokens++
					verifyVertexAssertion(t, request, key)
					fmt.Fprintf(response, `{"access_token":"token-%d","token_type":"Bearer"}`, tokens)
					return response.Result(), nil
				}
				if strings.HasPrefix(request.URL.String(), address) == false {
					t.Fatalf("unapproved request %s", request.URL)
				}
				requestPath := request.URL.RequestURI()
				if requestPath == "/media" {
					if request.Header.Get("Authorization") != "" || request.Header.Get("X-Goog-Api-Key") != "" {
						t.Fatal("credential leaked to media endpoint")
					}
				} else {
					verifyQueuedHeader(t, test.adapter, request, tokens)
				}
				switch requestPath {
				case test.submit:
					submits++
					body, _ := io.ReadAll(request.Body)
					if request.Method != http.MethodPost || string(body) != test.submitBody {
						t.Fatalf("unexpected submission %s %s", request.Method, body)
					}
					io.WriteString(response, test.submitted)
				case test.poll:
					polls++
					method := http.MethodGet
					if domain.Fits(test.adapter, "jimeng", "vertex-ai", "sunoapi-music", "sunoapi-lyrics") {
						method = http.MethodPost
					}
					if request.Method != method {
						t.Fatalf("unexpected poll method %s", request.Method)
					}
					if polls == 1 {
						response.WriteHeader(http.StatusTooManyRequests)
					} else {
						asset := strings.NewReplacer("ORIGIN", address, "VIDEO", base64.StdEncoding.EncodeToString(expectedAsset)).Replace(test.polled)
						io.WriteString(response, asset)
					}
				case "/v1/files/retrieve?file_id=123":
					fmt.Fprintf(response, `{"file":{"download_url":%q}}`, address+"/media")
				case "/media", "/v1/videos/job/content", "/v1beta/files/result:download?alt=media":
					downloads++
					response.Write(expectedAsset)
				default:
					t.Fatalf("unexpected request %s", request.URL)
				}
				return response.Result(), nil
			})
			snapshot := domain.ModelSnapshot{UpstreamModel: test.model, Channel: domain.Channel{AdapterID: test.adapter, AdapterVersion: Version, EndpointRef: "fixture", CredentialRef: "fixture", TimeoutMS: 5000}}
			id, err := registry.SubmitMediaTask(t.Context(), snapshot, "fixture")
			if err != nil || id == "" {
				t.Fatalf("submit = %q, %v", id, err)
			}
			if _, err := registry.PollMediaTask(t.Context(), snapshot, id); !errors.Is(err, domain.ErrUpstreamRateLimited) {
				t.Fatalf("poll limited = %v", err)
			}
			if _, err := registry.PollMediaTask(t.Context(), snapshot, "../wrong"); !errors.Is(err, domain.ErrUpstreamInvalidResponse) {
				t.Fatalf("invalid task ID = %v", err)
			}
			asset, err := registry.PollMediaTask(t.Context(), snapshot, id)
			if err != nil || asset.MIME != expectedMIME || !bytes.Equal(asset.Bytes, expectedAsset) {
				t.Fatalf("result = %q, %d bytes, %v", asset.MIME, len(asset.Bytes), err)
			}
			expectedDownloads := 1
			if domain.Fits(test.adapter, "vertex-ai", "sunoapi-lyrics") {
				expectedDownloads = 0
			}
			if submits != 1 || polls != 2 || downloads != expectedDownloads || (test.adapter == "vertex-ai" && tokens != 3) {
				t.Fatalf("submits %d, polls %d, downloads %d, tokens %d", submits, polls, downloads, tokens)
			}
		})
	}
}

func verifyQueuedHeader(t *testing.T, adapter string, request *http.Request, tokens int) {
	t.Helper()
	auth := request.Header.Get("Authorization")
	valid := auth == "Bearer fixture-credential"
	switch adapter {
	case "google":
		valid = auth == "" && request.Header.Get("X-Goog-Api-Key") == "fixture-credential"
	case "vertex-ai":
		valid = auth == fmt.Sprintf("Bearer token-%d", tokens)
	case "jimeng":
		valid = strings.HasPrefix(auth, "HMAC-SHA256 Credential=fixture-access/") && request.Header.Get("X-Content-Sha256") != ""
	case "kling":
		valid = strings.HasPrefix(auth, "Bearer ey") && strings.Count(auth, ".") == 2
	case "vidu":
		valid = auth == "Token fixture-credential"
	case "incho":
		valid = valid && request.Header.Get("X-Incho-Source") == "plugins"
	}
	if !valid {
		t.Fatalf("unexpected %s authentication headers", adapter)
	}
}

func verifyVertexAssertion(t *testing.T, request *http.Request, key *rsa.PrivateKey) {
	t.Helper()
	if err := request.ParseForm(); err != nil || request.PostForm.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" {
		t.Fatal("invalid OAuth request")
	}
	parts := strings.Split(request.PostForm.Get("assertion"), ".")
	if len(parts) != 3 {
		t.Fatal("invalid assertion shape")
	}
	assertion, err := base64.RawURLEncoding.DecodeString(parts[1])
	var claims providerObject
	if err != nil || json.Unmarshal(assertion, &claims) != nil || claims.text("aud") != vertexTokenURL || claims.text("iss") != "fixture@example.test" {
		t.Fatal("invalid assertion claims")
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err != nil || rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], signature) != nil {
		t.Fatal("invalid assertion signature")
	}
}

func TestQueuedSigningVectors(t *testing.T) {
	now := time.Unix(1700000000, 0)
	const credential = "fixture-access|fixture-secret"
	token, err := klingJWT(credential, now)
	const jwt = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjE3MDAwMDE4MDAsImlzcyI6ImZpeHR1cmUtYWNjZXNzIiwibmJmIjoxNjk5OTk5OTk1fQ."
	if err != nil || token != jwt+"zrROyh8vk5xIg2YOpK_GUk4H7hZFvGYL6MQyW110e74" {
		t.Fatalf("unexpected Kling vector %s", token)
	}
	request := httptest.NewRequest(http.MethodPost, "https://visual.volcengineapi.com/?Action=CVSync2AsyncGetResult&Version=2022-08-31", nil)
	if err := signJimeng(request, []byte(`{"req_key":"fixture","task_id":"job"}`), credential, now); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(request.Header.Get("Authorization"), "Signature=9aab8398d3b789c9fc56a2f3e2a3f05d85ff92168c33ed02ed6987405e7f71e5") {
		t.Fatalf("unexpected Jimeng vector %s", request.Header.Get("Authorization"))
	}
}

func TestQueuedCredentialAndResultBoundaries(t *testing.T) {
	const origin = "http://127.0.0.1:19081"
	const path = "/v1beta/models/veo/operations/job"
	const operation = "models/veo/operations/job"
	for _, address := range []string{
		"https://untrusted.example/v1beta/files/clip:download?alt=media",
		origin + "/private?alt=media",
		origin + "/v1beta/files/clip:download?alt=media&key=unsafe",
		origin + "/v1beta/files/%2e%2e:download?alt=media",
	} {
		t.Run(address, func(t *testing.T) {
			registry, err := New(map[string]string{"fixture": origin + "/v1beta/models"}, map[string]string{"fixture": "fixture-credential"})
			if err != nil {
				t.Fatal(err)
			}
			registry.client.Transport = queuedTransport(func(request *http.Request) (*http.Response, error) {
				if request.URL.String() != origin+path {
					t.Fatalf("unexpected destination %s", request.URL)
				}
				response := httptest.NewRecorder()
				fmt.Fprintf(response, `{"name":%q,"done":true,"response":{"generateVideoResponse":{"generatedVideos":[{"video":{"uri":%q}}]}}}`, operation, address)
				return response.Result(), nil
			})
			snapshot := domain.ModelSnapshot{UpstreamModel: "veo", Channel: domain.Channel{AdapterID: "google", AdapterVersion: Version, EndpointRef: "fixture", CredentialRef: "fixture"}}
			if _, err := registry.PollMediaTask(t.Context(), snapshot, operation); !errors.Is(err, domain.ErrUpstreamInvalidResponse) {
				t.Fatalf("got %v", err)
			}
		})
	}
	if _, err := lyricsAsset(strings.Repeat("字", 50000)); !errors.Is(err, domain.ErrMediaTooLarge) {
		t.Fatalf("oversize lyrics = %v", err)
	}
	if _, err := lyricsAsset("\x00"); !errors.Is(err, domain.ErrUpstreamInvalidResponse) {
		t.Fatalf("malformed lyrics = %v", err)
	}
}

func TestQueuedVertexStorage(t *testing.T) {
	const endpoint = "https://us-central1-aiplatform.googleapis.com/v1/projects/123456/locations/us-central1/publishers/google/models"
	const output = "gs://approved-bucket/midr/results/"
	const operation = "projects/123456/locations/us-central1/publishers/google/models/veo/operations/job"
	registry, err := New(map[string]string{"fixture": endpoint}, map[string]string{"fixture": "service-account-fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if err = registry.ConfigureVertexOutput(map[string]string{"fixture": output}); err != nil {
		t.Fatal(err)
	}
	snapshot := domain.ModelSnapshot{UpstreamModel: "veo", Channel: domain.Channel{AdapterID: "vertex-ai", AdapterVersion: Version, EndpointRef: "fixture", CredentialRef: "fixture"}}
	session, err := registry.queuedSession(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	call, err := session.submitCall("fixture")
	if err != nil || call.body["parameters"].(map[string]any)["storageUri"] != output {
		t.Fatalf("unexpected Vertex request %v, %v", call, err)
	}
	session.credential = "scoped-token"
	downloads := 0
	registry.client.Transport = queuedTransport(func(request *http.Request) (*http.Response, error) {
		downloads++
		const expected = "https://storage.googleapis.com/storage/v1/b/approved-bucket/o/midr%2Fresults%2Fjob%2Fvideo.mp4?alt=media"
		if request.URL.String() != expected || request.Header.Get("Authorization") != "Bearer scoped-token" || request.Method != http.MethodGet {
			t.Fatalf("unexpected Vertex media request %s", request.URL)
		}
		response := httptest.NewRecorder()
		io.WriteString(response, queuedVideoFixture)
		return response.Result(), nil
	})
	results := []struct {
		uri  string
		want error
	}{
		{output + "job/video.mp4", nil},
		{"gs://approved-bucket/midr/results-other/job/video.mp4", domain.ErrUpstreamInvalidResponse},
		{"gs://unapproved-bucket/midr/results/job/video.mp4", domain.ErrUpstreamInvalidResponse},
		{output + "%2e%2e/private.mp4", domain.ErrUpstreamInvalidResponse},
	}
	for _, item := range results {
		var response providerObject
		encoded := fmt.Sprintf(`{"name":%q,"done":true,"response":{"videos":[{"gcsUri":%q}]}}`, operation, item.uri)
		if err = json.Unmarshal([]byte(encoded), &response); err != nil {
			t.Fatal(err)
		}
		asset, err := session.operationResult(t.Context(), operation, response)
		if !errors.Is(err, item.want) || (item.want == nil && string(asset.Bytes) != queuedVideoFixture) {
			t.Fatalf("GCS result %s = %v, %q", item.uri, err, asset.MIME)
		}
	}
	if downloads != 1 {
		t.Fatalf("GCS downloads = %d", downloads)
	}
}
