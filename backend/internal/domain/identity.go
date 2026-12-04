package domain

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/mail"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

var (
	ErrInvalidInput       = errors.New("invalid input")
	ErrConflict           = errors.New("conflict")
	ErrNotFound           = errors.New("not found")
	ErrUnauthenticated    = errors.New("unauthenticated")
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrUnavailable        = errors.New("dependency unavailable")
	ErrForbidden          = errors.New("forbidden")
	ErrLinkExpired        = errors.New("link expired")
)

const passwordPrefix = "$argon2id$v=19$m=19456,t=2,p=1$"

func NormalizeEmail(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	address, err := mail.ParseAddress(value)
	if err != nil || address.Address != value || len(value) > 254 {
		return "", ErrInvalidInput
	}
	return value, nil
}

func ValidPassword(password string) bool {
	length := utf8.RuneCountInString(password)
	return utf8.ValidString(password) && length >= 15 && length <= 128
}

func CleanDisplayName(value string) (string, error) {
	value = strings.TrimSpace(value)
	length := utf8.RuneCountInString(value)
	if !utf8.ValidString(value) || length < 1 || length > 80 || strings.ContainsRune(value, 0) {
		return "", ErrInvalidInput
	}
	return value, nil
}

func HashPassword(password string) (string, error) {
	if !ValidPassword(password) {
		return "", ErrInvalidInput
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	encoding := base64.RawStdEncoding
	return passwordPrefix + encoding.EncodeToString(salt) + "$" + encoding.EncodeToString(passwordKey(password, salt)), nil
}

func VerifyPassword(encoded, password string) bool {
	if !ValidPassword(password) {
		return false
	}
	encoded, ok := strings.CutPrefix(encoded, passwordPrefix)
	if !ok {
		return false
	}
	saltValue, keyValue, ok := strings.Cut(encoded, "$")
	if !ok {
		return false
	}
	salt, saltError := base64.RawStdEncoding.DecodeString(saltValue)
	key, keyError := base64.RawStdEncoding.DecodeString(keyValue)
	return saltError == nil && keyError == nil && len(salt) == 16 && len(key) == 32 &&
		subtle.ConstantTimeCompare(passwordKey(password, salt), key) == 1
}

func passwordKey(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 2, 19*1024, 1, 32)
}
