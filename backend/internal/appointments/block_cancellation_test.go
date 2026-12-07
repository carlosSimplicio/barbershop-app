package appointments

import (
	"errors"
	"testing"

	"barbershop-app/backend/internal/auth"

	"github.com/google/uuid"
)

func TestCancellationReasonRequiresTextAndRejectsNUL(t *testing.T) {
	for _, invalid := range []string{"", " \t\n ", "motivo\x00"} {
		if _, err := NormalizeCancellationReason(invalid); !errors.Is(err, ErrCancellationReason) {
			t.Fatalf("reason accepted: %v", err)
		}
	}
	if reason, err := NormalizeCancellationReason("  Ajuste da jornada\n"); err != nil || reason != "Ajuste da jornada" {
		t.Fatal("valid reason was not normalized")
	}
}

func TestBlockCancellationScopeFollowsTheActorAndTarget(t *testing.T) {
	professional := uuid.New()
	for _, test := range []struct {
		role    string
		actor   uuid.UUID
		allowed bool
	}{
		{"owner", uuid.New(), true}, {"professional", professional, true},
		{"professional", uuid.New(), false}, {"customer", professional, false},
	} {
		principal := auth.Principal{Role: test.role, UserID: test.actor.String(), EstablishmentID: uuid.NewString()}
		if _, _, err := cancellationScope(principal, professional); (err == nil) != test.allowed {
			t.Errorf("scope for %s accepted = %t, want %t", test.role, err == nil, test.allowed)
		}
	}
}
