package domain

import "time"

type Account struct {
	ID           string `json:"id"`
	Email        string `json:"email"`
	DisplayName  string `json:"display_name"`
	Organization string `json:"organization_id"`
	Role         string `json:"role"`
	AuthVersion  int64  `json:"-"`
	PasswordHash string `json:"-"`
	Membership   string `json:"-"`
}

type Session struct {
	Account
	SessionID string
}

type SessionInfo struct {
	ID         string    `json:"id"`
	Current    bool      `json:"current"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
	ExpiresAt  time.Time `json:"expires_at"`
}
