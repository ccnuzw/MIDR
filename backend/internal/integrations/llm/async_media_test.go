package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"midr/backend/internal/domain"
)

func TestAsyncMediaAlibabaProtocol(t *testing.T) {
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	assets := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.RequestURI() != "/picture?signature=fixture" || request.Header.Get("Authorization") != "" {
			t.Errorf("unexpected asset request: %s %s", request.Method, request.URL)
			response.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = response.Write(picture.Bytes())
	}))
	defer assets.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Error("missing provider credential")
		}
		switch request.URL.Path {
		case AlibabaImagePath:
			var payload struct {
				Model      string            `json:"model"`
				Input      map[string]string `json:"input"`
				Parameters map[string]int    `json:"parameters"`
			}
			if request.Method != http.MethodPost || request.Header.Get("Content-Type") != "application/json" || request.Header.Get("X-DashScope-Async") != "enable" ||
				json.NewDecoder(request.Body).Decode(&payload) != nil || payload.Model != "fixture-model" || payload.Input["prompt"] != "blue circle" || payload.Parameters["n"] != 1 {
				t.Error("invalid Alibaba Image submission")
			}
			_, _ = io.WriteString(response, `{"output":{"task_id":"image-123","task_status":"PENDING"}}`)
		case "/api/v1/tasks/image-123":
			if request.Method != http.MethodGet || request.Header.Get("X-DashScope-Async") != "" {
				t.Error("invalid Alibaba Image poll")
			}
			_, _ = fmt.Fprintf(response, `{"output":{"task_id":"image-123","task_status":"SUCCEEDED","results":[{"url":%q}]}}`, assets.URL+"/picture?signature=fixture")
		case "/compatible-mode/v1/models":
			if request.Method != http.MethodGet {
				t.Error("probe must be read-only")
			}
			_, _ = io.WriteString(response, `{"data":[]}`)
		default:
			t.Errorf("unexpected provider path: %s", request.URL.Path)
			response.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()
	registry, snapshot := protocolFixture(t, AlibabaImage, upstream.URL+AlibabaImagePath, 2000)
	if err := registry.ConfigureMediaOrigins(map[string]string{"fixture": assets.URL}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Probe(t.Context(), snapshot); err != nil {
		t.Fatal(err)
	}
	id, err := registry.SubmitMediaTask(t.Context(), snapshot, "blue circle")
	if err != nil || id != "image-123" {
		t.Fatalf("submit = %q, %v", id, err)
	}
	content, err := registry.PollMediaTask(t.Context(), snapshot, id)
	if err != nil || content.MIME != "image/png" || !bytes.Equal(content.Bytes, picture.Bytes()) {
		t.Fatalf("poll = %q, %d bytes, %v", content.MIME, len(content.Bytes), err)
	}
	if err := registry.ConfigureMediaOrigins(map[string]string{"fixture": upstream.URL}); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.PollMediaTask(t.Context(), snapshot, id); !errors.Is(err, domain.ErrUpstreamInvalidResponse) {
		t.Fatalf("unapproved result source = %v", err)
	}
}

func TestAsyncMediaAlibabaOutcome(t *testing.T) {
	for _, fixture := range []struct {
		name       string
		statusCode int
		body       string
		submit     bool
		timeout    bool
		want       error
	}{
		{name: "submit-5xx", statusCode: 503, submit: true, want: domain.ErrMediaSubmissionUnknown},
		{name: "submit-timeout", timeout: true, submit: true, want: domain.ErrMediaSubmissionUnknown},
		{name: "submit-missing-id", body: `{"output":{"task_status":"PENDING"}}`, submit: true, want: domain.ErrMediaSubmissionUnknown},
		{name: "submit-explicit-rejection", body: `{"code":"InvalidParameter"}`, submit: true, want: domain.ErrUpstreamRejected},
		{name: "poll-timeout", timeout: true, want: domain.ErrMediaQueryRetry},
		{name: "poll-5xx", statusCode: 503, want: domain.ErrMediaQueryRetry},
		{name: "poll-rate-limit", statusCode: 429, want: domain.ErrUpstreamRateLimited},
		{name: "poll-malformed", body: `{"output":`, want: domain.ErrMediaQueryRetry},
		{name: "poll-pending", body: `{"output":{"task_status":"PENDING"}}`},
		{name: "poll-running", body: `{"output":{"task_status":"RUNNING"}}`},
		{name: "poll-failed", body: `{"output":{"task_status":"FAILED"}}`, want: domain.ErrUpstreamRejected},
		{name: "poll-canceled", body: `{"output":{"task_status":"CANCELED"}}`, want: domain.ErrUpstreamRejected},
		{name: "poll-unknown", body: `{"output":{"task_status":"UNKNOWN"}}`, want: domain.ErrUpstreamRejected},
		{name: "poll-invalid-id", body: `{"output":{"task_id":"other","task_status":"RUNNING"}}`, want: domain.ErrUpstreamInvalidResponse},
		{name: "poll-missing-result", body: `{"output":{"task_status":"SUCCEEDED"}}`, want: domain.ErrUpstreamInvalidResponse},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
				if fixture.timeout {
					select {
					case <-request.Context().Done():
					case <-time.After(time.Second):
					}
					return
				}
				if fixture.statusCode != 0 {
					response.WriteHeader(fixture.statusCode)
				}
				_, _ = io.WriteString(response, fixture.body)
			}))
			defer upstream.Close()
			registry, snapshot := protocolFixture(t, AlibabaImage, upstream.URL+AlibabaImagePath, 2000)
			if err := registry.ConfigureMediaOrigins(map[string]string{"fixture": upstream.URL}); err != nil {
				t.Fatal(err)
			}
			ctx := t.Context()
			if fixture.timeout {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 100*time.Millisecond)
				defer cancel()
			}
			var err error
			if fixture.submit {
				_, err = registry.SubmitMediaTask(ctx, snapshot, "fixture")
			} else {
				content, pollErr := registry.PollMediaTask(ctx, snapshot, "image-123")
				if len(content.Bytes) != 0 {
					t.Fatal("incomplete poll returned content")
				}
				err = pollErr
			}
			if !errors.Is(err, fixture.want) {
				t.Fatalf("outcome = %v, want %v", err, fixture.want)
			}
		})
	}
}
