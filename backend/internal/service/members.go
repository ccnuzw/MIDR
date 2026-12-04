package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"

	"midr/backend/internal/domain"
)

type MemberStore interface {
	FindAccount(context.Context, string) (domain.Account, error)
	Member(context.Context, domain.Session, string) (domain.Member, error)
	Members(context.Context, domain.Session, domain.MemberFilter) ([]domain.Member, error)
	Invitations(context.Context, domain.Session, domain.MemberFilter) ([]domain.Invitation, error)
	Audit(context.Context, domain.Session, domain.MemberFilter) ([]domain.AuditEvent, error)
	ChangeMember(context.Context, domain.Session, string, string, string, string) (domain.Member, error)
	TransferOwnership(context.Context, domain.Session, string, string) error
	IssueInvitation(context.Context, domain.Session, string, []byte, string) (domain.ActionLink, error)
	RevokeInvitation(context.Context, domain.Session, string, string) error
	IssueReset(context.Context, domain.Session, string, []byte, string) (domain.ActionLink, error)
	AcceptInvitation(context.Context, []byte, string, string, string) error
	ApplyReset(context.Context, []byte, string, string) error
}

type MemberService struct{ Store MemberStore }

func (service MemberService) Issue(ctx context.Context, actor domain.Session, value, origin, requestID string, reset bool) (domain.ActionLink, error) {
	var link domain.ActionLink
	if !domain.IsAdmin(actor.Role) {
		return link, domain.ErrForbidden
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return link, err
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	path := "/accept-invitation"
	var err error
	if reset {
		path = "/reset-password"
		link, err = service.Store.IssueReset(ctx, actor, value, tokenDigest(token), requestID)
	} else {
		email, err := domain.NormalizeEmail(value)
		if err != nil {
			return link, err
		}
		link, err = service.Store.IssueInvitation(ctx, actor, email, tokenDigest(token), requestID)
		if err != nil {
			return link, err
		}
	}
	if err == nil {
		link.ActionURL = origin + path + "#token=" + token
	}
	return link, err
}

func (service MemberService) Consume(ctx context.Context, token, name, password, requestID string, reset bool) error {
	decoded, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(decoded) != 32 {
		return domain.ErrLinkExpired
	}
	if !reset {
		name, err = domain.CleanDisplayName(name)
		if err != nil {
			return err
		}
	}
	hash, err := domain.HashPassword(password)
	if err != nil {
		return err
	}
	if reset {
		return service.Store.ApplyReset(ctx, tokenDigest(token), hash, requestID)
	}
	return service.Store.AcceptInvitation(ctx, tokenDigest(token), name, hash, requestID)
}

func (service MemberService) Transfer(ctx context.Context, actor domain.Session, id, password, requestID string) error {
	if actor.Role != "owner" {
		return domain.ErrForbidden
	}
	account, err := service.Store.FindAccount(ctx, actor.Email)
	if err != nil {
		return err
	}
	if account.AuthVersion != actor.AuthVersion || account.Role != "owner" || account.Membership != "active" {
		return domain.ErrUnauthenticated
	}
	if !domain.VerifyPassword(account.PasswordHash, password) {
		return domain.ErrInvalidCredentials
	}
	return service.Store.TransferOwnership(ctx, actor, id, requestID)
}
