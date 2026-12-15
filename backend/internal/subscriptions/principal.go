package subscriptions

import (
	"fmt"

	"barbershop-app/backend/internal/auth"

	"github.com/google/uuid"
)

func ownerTenantID(principal auth.Principal) (uuid.UUID, error) {
	if principal.Role != "owner" {
		return uuid.Nil, errForbidden
	}
	tenantID, err := uuid.Parse(principal.EstablishmentID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("parse authenticated establishment: %w", err)
	}
	return tenantID, nil
}
