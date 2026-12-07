package clients

import (
	"errors"
	"strings"
	"unicode/utf8"

	"barbershop-app/backend/internal/platform/phone"
)

var (
	ErrInvalidName  = errors.New("invalid client name")
	ErrInvalidPhone = errors.New("invalid client phone")
)

type Identity struct {
	Name  string
	Phone string
}

func NormalizeIdentity(name, rawPhone string) (Identity, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsRune(name, 0) || !utf8.ValidString(name) {
		return Identity{}, ErrInvalidName
	}
	normalized, ok := phone.NormalizeBrazilian(rawPhone)
	if !ok {
		return Identity{}, ErrInvalidPhone
	}
	return Identity{Name: name, Phone: normalized}, nil
}
