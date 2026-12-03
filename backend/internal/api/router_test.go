package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestReadiness(t *testing.T) {
	for _, trial := range []struct {
		name string
		err  error
		code int
		want string
	}{
		{"ready", nil, http.StatusOK, "ok"},
		{"offline", errors.New("private connection details"), http.StatusServiceUnavailable, "unavailable"},
	} {
		t.Run(trial.name, func(t *testing.T) {
			router := Router(map[string]Check{"postgres": func(context.Context) error { return trial.err }})
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/readyz", nil))
			var result struct {
				Status   string            `json:"status"`
				Services map[string]string `json:"services"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if response.Code != trial.code || result.Status != trial.want || result.Services["postgres"] != trial.want {
				t.Fatalf("unexpected readiness: %d %s", response.Code, response.Body.String())
			}
		})
	}
}
