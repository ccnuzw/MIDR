package domain

import "errors"

var (
	ErrUpstreamTimeout         = errors.New("upstream timeout")
	ErrUpstreamRateLimited     = errors.New("upstream rate limited")
	ErrUpstreamRejected        = errors.New("upstream rejected")
	ErrUpstreamInvalidResponse = errors.New("upstream invalid response")
)

type Channel struct {
	ID             string `json:"id"`
	Key            string `json:"key"`
	Revision       int    `json:"revision"`
	AdapterID      string `json:"adapter_id"`
	AdapterVersion string `json:"adapter_version"`
	EndpointRef    string `json:"endpoint_ref"`
	CredentialRef  string `json:"credential_ref"`
	TimeoutMS      int    `json:"timeout_ms"`
	Enabled        bool   `json:"enabled"`
	Configured     bool   `json:"configured"`
}

type Model struct {
	ID                string     `json:"id"`
	Alias             string     `json:"alias"`
	Revision          int        `json:"revision"`
	ChannelRevisionID string     `json:"channel_revision_id"`
	UpstreamModel     string     `json:"upstream_model"`
	MaxOutputTokens   int        `json:"max_output_tokens"`
	ValidationState   string     `json:"validation_state"`
	Active            bool       `json:"active"`
	LastTest          *ModelTest `json:"last_test,omitempty"`
}

type ModelTest struct {
	ID        string `json:"test_id"`
	State     string `json:"state"`
	ErrorCode string `json:"error_code,omitempty"`
	LatencyMS int64  `json:"latency_ms"`
	RequestID string `json:"request_id"`
}

type ModelOption struct {
	Alias     string `json:"alias"`
	Label     string `json:"label"`
	AdapterID string `json:"-"`
}

type ModelSnapshot struct {
	Model
	Channel Channel
}

type TextMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type TextResult struct {
	Text         string `json:"text"`
	FinishReason string `json:"finish_reason"`
}

type AdapterInfo struct {
	ID           string   `json:"id"`
	Version      string   `json:"version"`
	Capabilities []string `json:"capabilities"`
	ProbeScope   string   `json:"probe_scope,omitempty"`
}
