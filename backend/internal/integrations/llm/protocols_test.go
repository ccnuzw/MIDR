package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"midr/backend/internal/domain"
)

func TestTextProtocolMapping(t *testing.T) {
	turns := []domain.TextMessage{{Role: "system", Content: "First"}, {Role: "system", Content: "Second"}, {Role: "user", Content: "Question"}, {Role: "assistant", Content: "Prior answer"}, {Role: "user", Content: "Follow-up"}}
	fixtures := []struct {
		adapter, path, bearer, apiKey, version, input, output string
	}{
		{"anthropic", "/v1/messages", "", "fixture-key", "2023-06-01", `{"model":"fixture-model","system":"First\n\nSecond","messages":[{"role":"user","content":"Question"},{"role":"assistant","content":"Prior answer"},{"role":"user","content":"Follow-up"}],"max_tokens":40}`, `{"type":"message","stop_reason":"end_turn","content":[{"type":"thinking","thinking":"hidden"},{"type":"text","text":"Hello "},{"type":"text","text":"world"}]}`},
		{"openai-responses", "/proxy/v1/responses", "Bearer fixture-key", "", "", `{"model":"fixture-model","input":[{"role":"system","content":"First"},{"role":"system","content":"Second"},{"role":"user","content":"Question"},{"role":"assistant","content":"Prior answer"},{"role":"user","content":"Follow-up"}],"max_output_tokens":40,"store":false}`, `{"status":"completed","output":[{"type":"reasoning","summary":[{"text":"hidden"}]},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Hello "}]},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"world"}]}]}`},
	}
	for _, fixture := range fixtures {
		t.Run(fixture.adapter, func(t *testing.T) {
			var expected map[string]any
			if err := json.Unmarshal([]byte(fixture.input), &expected); err != nil {
				t.Fatal(err)
			}
			upstream := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
				if request.Method != http.MethodPost || request.URL.Path != fixture.path || request.Header.Get("Content-Type") != "application/json" || request.Header.Get("Authorization") != fixture.bearer || request.Header.Get("x-api-key") != fixture.apiKey || request.Header.Get("anthropic-version") != fixture.version {
					t.Error("unexpected request method, path or authentication headers")
					response.WriteHeader(http.StatusBadRequest)
					return
				}
				var body map[string]any
				if err := json.NewDecoder(request.Body).Decode(&body); err != nil || !reflect.DeepEqual(body, expected) {
					t.Errorf("unexpected request body: %+v (%v)", body, err)
					response.WriteHeader(http.StatusBadRequest)
					return
				}
				_, _ = response.Write([]byte(fixture.output))
			}))
			defer upstream.Close()
			registry, snapshot := protocolFixture(t, fixture.adapter, upstream.URL+fixture.path, 2000)
			catalog := registry.Catalog()
			registered := false
			for _, entry := range catalog {
				if entry.ID == fixture.adapter && entry.Version == Version && reflect.DeepEqual(entry.Capabilities, []string{"text"}) {
					registered = true
				}
			}
			if !registered {
				t.Fatalf("%s missing from catalog", fixture.adapter)
			}
			got, err := registry.Complete(t.Context(), snapshot, turns, 40)
			if err != nil || got != (domain.TextResult{Text: "Hello world", FinishReason: "stop"}) {
				t.Fatalf("unexpected result: %+v (%v)", got, err)
			}
			if fixture.adapter == "anthropic" {
				late := []domain.TextMessage{turns[2], turns[0], turns[4]}
				if _, err := registry.Complete(t.Context(), snapshot, late, 40); !errors.Is(err, domain.ErrInvalidInput) {
					t.Fatalf("late system instruction: %v", err)
				}
			}
		})
	}
}

func TestTextProtocolResults(t *testing.T) {
	fixtures := []struct {
		name, adapter, body string
		wantErr             error
	}{
		{"anthropic token cap", "anthropic", `{"stop_reason":"max_tokens","content":[{"type":"text","text":"partial"}]}`, nil},
		{"responses token cap", "openai-responses", `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"partial"}]}]}`, nil},
		{"anthropic refusal", "anthropic", `{"stop_reason":"refusal","content":[{"type":"text","text":"sensitive upstream detail"}]}`, domain.ErrUpstreamRejected},
		{"anthropic empty", "anthropic", `{"stop_reason":"end_turn","content":[{"type":"text","text":" "}]}`, domain.ErrUpstreamInvalidResponse},
		{"anthropic tool stop", "anthropic", `{"stop_reason":"tool_use","content":[{"type":"text","text":"unsupported"}]}`, domain.ErrUpstreamInvalidResponse},
		{"responses filter", "openai-responses", `{"status":"incomplete","incomplete_details":{"reason":"content_filter"},"output":[]}`, domain.ErrUpstreamRejected},
		{"responses refusal", "openai-responses", `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"refusal","refusal":"sensitive upstream detail"}]}]}`, domain.ErrUpstreamRejected},
		{"responses failed", "openai-responses", `{"status":"failed","error":{"message":"sensitive upstream detail"}}`, domain.ErrUpstreamRejected},
		{"responses non-text", "openai-responses", `{"status":"completed","output":[{"type":"reasoning"}]}`, domain.ErrUpstreamInvalidResponse},
		{"responses in progress", "openai-responses", `{"status":"in_progress","output":[]}`, domain.ErrUpstreamInvalidResponse},
	}
	for _, fixture := range fixtures {
		t.Run(fixture.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) { _, _ = response.Write([]byte(fixture.body)) }))
			defer upstream.Close()
			registry, snapshot := protocolFixture(t, fixture.adapter, upstream.URL, 2000)
			result, err := registry.Complete(t.Context(), snapshot, []domain.TextMessage{{Role: "user", Content: "fixture"}}, 12)
			if !errors.Is(err, fixture.wantErr) {
				t.Fatalf("error: %v, want %v", err, fixture.wantErr)
			}
			if fixture.wantErr == nil && result != (domain.TextResult{Text: "partial", FinishReason: "length"}) {
				t.Fatalf("invalid truncation result: %+v", result)
			}
			if fixture.wantErr != nil && result != (domain.TextResult{}) {
				t.Fatal("upstream error returned user-visible content")
			}
		})
	}
}

func TestTextProtocolTransport(t *testing.T) {
	for _, adapter := range []string{"anthropic", "openai-responses"} {
		t.Run(adapter, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
				switch request.URL.Path {
				case "/rate":
					response.WriteHeader(http.StatusTooManyRequests)
					_, _ = response.Write([]byte("fixture-key"))
				case "/denied":
					response.WriteHeader(http.StatusUnauthorized)
					_, _ = response.Write([]byte("fixture-key"))
				case "/redirect":
					http.Redirect(response, request, "/forbidden", http.StatusTemporaryRedirect)
				case "/forbidden":
					t.Error("upstream redirect followed")
				case "/timeout":
					_, _ = io.Copy(io.Discard, request.Body)
					<-request.Context().Done()
				case "/malformed":
					_, _ = response.Write([]byte(`{"malformed`))
				case "/oversize":
					_, _ = response.Write([]byte(strings.Repeat("x", (2<<20)+1)))
				}
			}))
			defer upstream.Close()
			for _, fixture := range []struct {
				path string
				want error
			}{{"/rate", domain.ErrUpstreamRateLimited}, {"/denied", domain.ErrUpstreamRejected}, {"/redirect", domain.ErrUpstreamRejected}, {"/timeout", domain.ErrUpstreamTimeout}, {"/malformed", domain.ErrUpstreamInvalidResponse}, {"/oversize", domain.ErrUpstreamInvalidResponse}} {
				t.Run(fixture.path, func(t *testing.T) {
					timeout := 2000
					if fixture.path == "/timeout" {
						timeout = 40
					}
					registry, snapshot := protocolFixture(t, adapter, upstream.URL+fixture.path, timeout)
					_, err := registry.Complete(context.Background(), snapshot, []domain.TextMessage{{Role: "user", Content: "fixture"}}, 12)
					if !errors.Is(err, fixture.want) || strings.Contains(err.Error(), "fixture-key") {
						t.Fatalf("error: %v, want %v", err, fixture.want)
					}
				})
			}
		})
	}
}

func TestTextProtocolProbeBudget(t *testing.T) {
	for _, fixture := range []struct {
		adapter, tokenField, response string
		budget, limit                 int
	}{
		{Compatible, "max_tokens", `{"choices":[{"message":{"content":"OK"},"finish_reason":"stop"}]}`, 1800, 16},
		{Anthropic, "max_tokens", `{"stop_reason":"end_turn","content":[{"type":"text","text":"OK"}]}`, 1800, 16},
		{Responses, "max_output_tokens", `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"OK"}]}]}`, 1800, 512},
		{Responses, "max_output_tokens", `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"OK"}]}]}`, 64, 64},
	} {
		t.Run(fixture.adapter, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
				var body map[string]any
				if err := json.NewDecoder(request.Body).Decode(&body); err != nil || body[fixture.tokenField] != float64(fixture.limit) {
					t.Errorf("unexpected probe budget: %+v (%v)", body, err)
					response.WriteHeader(http.StatusBadRequest)
					return
				}
				_, _ = response.Write([]byte(fixture.response))
			}))
			defer upstream.Close()
			registry, snapshot := protocolFixture(t, fixture.adapter, upstream.URL, 2000)
			snapshot.MaxOutputTokens = fixture.budget
			if err := registry.Probe(t.Context(), snapshot); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func protocolFixture(t *testing.T, adapter, endpoint string, timeout int) (*Registry, domain.ModelSnapshot) {
	t.Helper()
	registry, err := New(map[string]string{"fixture": endpoint}, map[string]string{"fixture": "fixture-key"})
	if err != nil {
		t.Fatal(err)
	}
	snapshot := domain.ModelSnapshot{
		Model:   domain.Model{UpstreamModel: "fixture-model", MaxOutputTokens: 40},
		Channel: domain.Channel{AdapterID: adapter, AdapterVersion: Version, EndpointRef: "fixture", CredentialRef: "fixture", TimeoutMS: timeout},
	}
	return registry, snapshot
}
