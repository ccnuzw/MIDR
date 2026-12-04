package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"midr/backend/internal/domain"
)

type Client struct {
	URL   string
	Token string
}

var transport = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (client Client) Call(ctx context.Context, actor domain.Session, requestID, method, path string, input any) (json.RawMessage, int, error) {
	if client.URL == "" || client.Token == "" {
		return nil, 0, domain.ErrUnavailable
	}
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return nil, 0, err
		}
		body = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(client.URL, "/")+"/internal/v1"+path, body)
	if err != nil {
		return nil, 0, domain.ErrUnavailable
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("Authorization", "Bearer "+client.Token)
	request.Header.Set("X-MIDR-Organization", actor.Organization)
	request.Header.Set("X-MIDR-Account", actor.ID)
	request.Header.Set("X-MIDR-Auth-Version", strconv.FormatInt(actor.AuthVersion, 10))
	request.Header.Set("X-Request-ID", requestID)
	response, err := transport.Do(request)
	if err != nil {
		return nil, 0, domain.ErrUnavailable
	}
	defer response.Body.Close()
	const maxBody = 8 << 20
	data, err := io.ReadAll(io.LimitReader(response.Body, maxBody+1))
	if err != nil || len(data) > maxBody || !json.Valid(data) {
		return nil, 0, domain.ErrUnavailable
	}
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		return data, response.StatusCode, nil
	}
	var failure struct{ Code string }
	if json.Unmarshal(data, &failure) != nil {
		return nil, 0, domain.ErrUnavailable
	}
	switch failure.Code {
	case "NOT_FOUND":
		err = domain.ErrNotFound
	case "CONFLICT":
		err = domain.ErrConflict
	case "INVALID_INPUT":
		err = domain.ErrInvalidInput
	case "UNAUTHENTICATED":
		err = domain.ErrUnauthenticated
	case "FORBIDDEN":
		err = domain.ErrForbidden
	default:
		err = domain.ErrUnavailable
	}
	return nil, response.StatusCode, err
}

type Execution struct {
	State       string `json:"state"`
	Snapshot    string `json:"snapshot_id"`
	AuthVersion int64  `json:"auth_version"`
}

func (client Client) Execution(ctx context.Context, actor domain.Session, requestID, id string) (Execution, error) {
	var execution Execution
	data, _, err := client.Call(ctx, actor, requestID, http.MethodGet, "/runs/"+id+"/execution-context", nil)
	if errors.Is(err, domain.ErrNotFound) {
		return execution, domain.ErrForbidden
	}
	if err != nil || json.Unmarshal(data, &execution) != nil || execution.Snapshot == "" || execution.AuthVersion < 1 {
		return execution, domain.ErrUnavailable
	}
	return execution, nil
}
