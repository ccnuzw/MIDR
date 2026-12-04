package domain

import "time"

type Member struct {
	ID          string    `json:"id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
	Role        string    `json:"role"`
	State       string    `json:"state"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type Invitation struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	State     string    `json:"state"`
	ExpiresAt time.Time `json:"expires_at"`
	CreatedAt time.Time `json:"created_at"`
}

type ActionLink struct {
	ID        string    `json:"id"`
	ActionURL string    `json:"action_url"`
	ExpiresAt time.Time `json:"expires_at"`
}

type AuditEvent struct {
	ID        string    `json:"id"`
	ActorID   *string   `json:"actor_id"`
	Action    string    `json:"action"`
	TargetID  string    `json:"target_id"`
	Result    string    `json:"result"`
	RequestID string    `json:"request_id"`
	CreatedAt time.Time `json:"created_at"`
}

type MemberFilter struct {
	Query, Role, State, Action, TargetID string
	From, To, Before                     time.Time
	BeforeID                             string
	Limit                                int
}

func IsAdmin(role string) bool { return role == "owner" || role == "admin" }

func CanManage(actor string, target string) bool {
	return (actor == "owner" && (target == "admin" || target == "member")) || (actor == "admin" && target == "member")
}

func Fits(value string, options ...string) bool {
	for _, option := range options {
		if value == option {
			return true
		}
	}
	return false
}
