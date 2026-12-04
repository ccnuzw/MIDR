package llm

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"midr/backend/internal/domain"
)

func TestTextAdapterContract(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		var input struct {
			Model     string
			Messages  []domain.TextMessage
			MaxTokens int `json:"max_tokens"`
		}
		if request.Method != http.MethodPost || request.Header.Get("Authorization") != "Bearer fixture-only" || json.NewDecoder(request.Body).Decode(&input) != nil || input.Model != "fixture" || len(input.Messages) != 1 || input.MaxTokens != 12 {
			response.WriteHeader(http.StatusBadRequest)
			return
		}
		_, _ = response.Write([]byte(`{"choices":[{"message":{"content":"OK"},"finish_reason":"stop"}]}`))
	}))
	defer upstream.Close()
	registry, err := New(map[string]string{"fixture": upstream.URL}, map[string]string{"fixture": "fixture-only"})
	if err != nil {
		t.Fatal(err)
	}
	for _, channel := range []domain.Channel{{AdapterID: Mock, AdapterVersion: Version}, {AdapterID: Compatible, AdapterVersion: Version, EndpointRef: "fixture", CredentialRef: "fixture", TimeoutMS: 2000}} {
		result, err := registry.Complete(t.Context(), domain.ModelSnapshot{Model: domain.Model{UpstreamModel: "fixture", MaxOutputTokens: 12}, Channel: channel}, []domain.TextMessage{{Role: "user", Content: "OK"}}, 12)
		if err != nil || result.Text == "" || result.FinishReason != "stop" {
			t.Fatalf("%s contract failed: %+v, %v", channel.AdapterID, result, err)
		}
	}
}
