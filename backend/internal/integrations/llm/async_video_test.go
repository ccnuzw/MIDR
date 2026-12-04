package llm

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"midr/backend/internal/domain"
)

func TestAsyncVideoDashScope(t *testing.T) {
	for _, fixture := range []struct {
		name, resultPath string
		want             error
	}{
		{"success", "/clip.mp4", nil},
		{"format", "/wrong", domain.ErrUpstreamInvalidResponse},
		{"declared-size", "/large", domain.ErrMediaTooLarge},
		{"chunked-size", "/chunked", domain.ErrMediaTooLarge},
		{"redirect", "/redirect", domain.ErrUpstreamRejected},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			media := []byte("\x00\x00\x00\x14ftypisom\x00\x00\x02\x00mp41\x00\x00\x00\x09moovx\x00\x00\x00\x09mdatx")
			assets := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
				if request.Method != http.MethodGet || request.Header.Get("Authorization") != "" || request.URL.RawQuery != "fixture=1" {
					t.Error("invalid result download request")
				}
				switch request.URL.Path {
				case "/clip.mp4":
					_, _ = response.Write(media)
				case "/wrong":
					response.Header().Set("Content-Type", "video/mp4")
					_, _ = io.WriteString(response, "not a video")
				case "/large":
					response.Header().Set("Content-Length", fmt.Sprint(domain.MaxMediaBytes+1))
				case "/chunked":
					response.(http.Flusher).Flush()
					_, _ = response.Write(make([]byte, domain.MaxMediaBytes+1))
				case "/redirect":
					http.Redirect(response, request, "/must-not-follow", http.StatusFound)
				default:
					t.Error("unexpected asset path")
				}
			}))
			defer assets.Close()
			upstream := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
				if request.Header.Get("Authorization") != "Bearer fixture-key" {
					t.Error("missing provider credential")
				}
				switch request.URL.Path {
				case AlibabaVideoPath:
					var payload struct {
						Model      string                  `json:"model"`
						Input      struct{ Prompt string } `json:"input"`
						Parameters struct {
							Resolution string
							Ratio      string
							Duration   int
						} `json:"parameters"`
					}
					if request.Method != http.MethodPost || request.Header.Get("X-DashScope-Async") != "enable" || json.NewDecoder(request.Body).Decode(&payload) != nil ||
						payload.Model != AlibabaVideoModel || payload.Input.Prompt != "blue square" || payload.Parameters.Resolution != "720P" || payload.Parameters.Ratio != "16:9" || payload.Parameters.Duration != 5 {
						t.Error("invalid video submission")
					}
					_, _ = io.WriteString(response, `{"output":{"task_id":"video-123","task_status":"PENDING"}}`)
				case "/api/v1/tasks/video-123":
					if request.Method != http.MethodGet {
						t.Error("invalid poll method")
					}
					_, _ = fmt.Fprintf(response, `{"output":{"task_id":"video-123","task_status":"SUCCEEDED","video_url":%q}}`, assets.URL+fixture.resultPath+"?fixture=1")
				default:
					t.Errorf("unexpected provider path %s", request.URL.Path)
				}
			}))
			defer upstream.Close()
			registry, snapshot := protocolFixture(t, AlibabaVideo, upstream.URL+AlibabaVideoPath, 1000)
			if err := registry.ConfigureMediaOrigins(map[string]string{"fixture": assets.URL}); err != nil {
				t.Fatal(err)
			}
			if _, err := registry.SubmitMediaTask(t.Context(), snapshot, "unsupported model"); !errors.Is(err, domain.ErrUnavailable) {
				t.Fatalf("unsupported model = %v", err)
			}
			snapshot.UpstreamModel = AlibabaVideoModel
			id, err := registry.SubmitMediaTask(t.Context(), snapshot, "blue square")
			if err != nil || id != "video-123" {
				t.Fatalf("submit = %q, %v", id, err)
			}
			content, err := registry.PollMediaTask(t.Context(), snapshot, id)
			if !errors.Is(err, fixture.want) || (fixture.want == nil && (content.MIME != "video/mp4" || string(content.Bytes) != string(media))) || (fixture.want != nil && len(content.Bytes) != 0) {
				t.Fatalf("poll = %q, %d bytes, %v", content.MIME, len(content.Bytes), err)
			}
		})
	}
}
