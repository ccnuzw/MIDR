package domain

import (
	"errors"
	"time"
)

const MaxMediaBytes = 8 << 20

var ErrMediaTooLarge = errors.New("media exceeds storage limit")

type MediaAsset struct {
	ID        string    `json:"id"`
	Model     string    `json:"model_alias"`
	MIME      string    `json:"mime"`
	Size      int       `json:"size"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type MediaContent struct {
	MIME  string
	Bytes []byte
}

type MediaModel struct {
	Alias      string `json:"alias"`
	Capability string `json:"capability"`
}
