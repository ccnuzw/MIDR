package service

import (
	"context"
	"strings"
	"unicode/utf8"

	"midr/backend/internal/domain"
)

type BootstrapStore interface {
	CreateOrganizationOwner(ctx context.Context, organization, email, passwordHash string) error
}

func Bootstrap(ctx context.Context, store BootstrapStore, organization, email, password string) error {
	organization = strings.TrimSpace(organization)
	if length := utf8.RuneCountInString(organization); length < 1 || length > 120 || strings.ContainsRune(organization, 0) {
		return domain.ErrInvalidInput
	}
	email, err := domain.NormalizeEmail(email)
	if err != nil {
		return err
	}
	passwordHash, err := domain.HashPassword(password)
	if err != nil {
		return err
	}
	return store.CreateOrganizationOwner(ctx, organization, email, passwordHash)
}
