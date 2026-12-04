package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"time"

	"midr/backend/internal/domain"
)

type AccountStore interface {
	FindAccount(context.Context, string) (domain.Account, error)
	CreateSession(context.Context, domain.Account, []byte) error
	ResolveSession(context.Context, []byte) (domain.Session, error)
	UpdateDisplayName(context.Context, domain.Session, string) error
	ListSessions(context.Context, domain.Session, time.Time, string, int) ([]domain.SessionInfo, error)
	RevokeSession(context.Context, domain.Session, string) error
	ChangePassword(context.Context, domain.Session, string) error
}

type LoginLimiter interface {
	CheckLogin(context.Context, string, string) (time.Duration, error)
}

type AccountService struct {
	Store     AccountStore
	Limiter   LoginLimiter
	dummyHash string
}

type RateLimited struct{ RetryAfter time.Duration }

func (RateLimited) Error() string { return "rate limited" }

func NewAccountService(store AccountStore, limiter LoginLimiter) (*AccountService, error) {
	dummyHash, err := domain.HashPassword("timing equalizer dummy password")
	if err != nil {
		return nil, err
	}
	return &AccountService{Store: store, Limiter: limiter, dummyHash: dummyHash}, nil
}

func (service *AccountService) Login(ctx context.Context, email, password, source string) (domain.Session, string, error) {
	normalized, emailError := domain.NormalizeEmail(email)
	if service.Limiter == nil {
		return domain.Session{}, "", domain.ErrUnavailable
	}
	wait, err := service.Limiter.CheckLogin(ctx, normalized, source)
	if err != nil {
		return domain.Session{}, "", domain.ErrUnavailable
	}
	if wait > 0 {
		return domain.Session{}, "", RateLimited{wait}
	}
	account := domain.Account{}
	if emailError == nil {
		account, err = service.Store.FindAccount(ctx, normalized)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return domain.Session{}, "", err
		}
	}
	hash := account.PasswordHash
	if hash == "" {
		hash = service.dummyHash
	}
	if !domain.VerifyPassword(hash, password) || account.Membership != "active" {
		return domain.Session{}, "", domain.ErrInvalidCredentials
	}
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return domain.Session{}, "", err
	}
	token := base64.RawURLEncoding.EncodeToString(random)
	if err := service.Store.CreateSession(ctx, account, tokenDigest(token)); err != nil {
		return domain.Session{}, "", err
	}
	session, err := service.Resolve(ctx, token)
	return session, token, err
}

func (service *AccountService) Resolve(ctx context.Context, token string) (domain.Session, error) {
	random, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(random) != 32 {
		return domain.Session{}, domain.ErrUnauthenticated
	}
	return service.Store.ResolveSession(ctx, tokenDigest(token))
}

func (service *AccountService) UpdateProfile(ctx context.Context, session domain.Session, name string) (domain.Session, error) {
	name, err := domain.CleanDisplayName(name)
	if err != nil {
		return domain.Session{}, err
	}
	if err := service.Store.UpdateDisplayName(ctx, session, name); err != nil {
		return domain.Session{}, err
	}
	session.DisplayName = name
	return session, nil
}

func (service *AccountService) UpdatePassword(ctx context.Context, session domain.Session, current, replacement string) error {
	if !domain.ValidPassword(replacement) {
		return domain.ErrInvalidInput
	}
	account, err := service.Store.FindAccount(ctx, session.Email)
	if errors.Is(err, domain.ErrNotFound) || (err == nil && (account.Membership != "active" || account.AuthVersion != session.AuthVersion)) {
		return domain.ErrUnauthenticated
	}
	if err != nil {
		return err
	}
	if !domain.VerifyPassword(account.PasswordHash, current) {
		return domain.ErrInvalidCredentials
	}
	hash, err := domain.HashPassword(replacement)
	if err != nil {
		return err
	}
	return service.Store.ChangePassword(ctx, session, hash)
}

func tokenDigest(token string) []byte {
	digest := sha256.Sum256([]byte(token))
	return digest[:]
}

func CSRFToken(token string) string {
	digest := sha256.Sum256([]byte("midr.csrf.v1:" + token))
	return base64.RawURLEncoding.EncodeToString(digest[:])
}
