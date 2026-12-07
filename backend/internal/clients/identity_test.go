package clients

import (
	"errors"
	"testing"
)

func TestNormalizeIdentityTrimsNameAndNormalizesEquivalentPhones(t *testing.T) {
	for _, test := range []struct {
		phone string
		want  string
	}{
		{"(11) 0000-0000", "+551100000000"},
		{"+55 (11) 0000.0000", "+551100000000"},
		{"(11) 00000-0000", "+5511000000000"},
		{"5511000000000", "+5511000000000"},
	} {
		identity, err := NormalizeIdentity("  Nome fictício\t", test.phone)
		if err != nil || identity.Name != "Nome fictício" || identity.Phone != test.want {
			t.Errorf("unexpected normalized identity for %q: %v", test.phone, err)
		}
	}
}

func TestNormalizeIdentityRejectsInvalidInput(t *testing.T) {
	for _, test := range []struct {
		label string
		name  string
		phone string
		want  error
	}{
		{"blank name", " \t\n", "1100000000", ErrInvalidName},
		{"NUL in name", "Nome\x00", "1100000000", ErrInvalidName},
		{"missing DDD", "Nome fictício", "0000-0000", ErrInvalidPhone},
		{"foreign country code", "Nome fictício", "+1 1100000000", ErrInvalidPhone},
	} {
		t.Run(test.label, func(t *testing.T) {
			if _, err := NormalizeIdentity(test.name, test.phone); !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
		})
	}
}
