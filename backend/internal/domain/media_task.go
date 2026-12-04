package domain

import (
	"errors"
	"time"
)

var (
	ErrMediaQueueFull         = errors.New("media queue full")
	ErrMediaSubmissionUnknown = errors.New("media submission unknown")
	ErrMediaQueryRetry        = errors.New("media query may be retried")
)

type MediaTask struct {
	ID        string    `json:"id"`
	Model     string    `json:"model_alias"`
	State     string    `json:"state"`
	ErrorCode string    `json:"error_code,omitempty"`
	AssetID   string    `json:"asset_id,omitempty"`
	AssetMIME string    `json:"asset_mime,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type MediaTaskWork struct {
	MediaTask
	Actor      Session
	RevisionID string
	Prompt     string
	UpstreamID string
	Lease      string
	Polls      int
	Deadline   time.Time
}

type MediaTaskStep struct {
	State      string
	ErrorCode  string
	UpstreamID string
	Delay      time.Duration
}
