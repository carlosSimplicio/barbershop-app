package professionals

import (
	"context"
	"errors"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/entitlements"
)

type DefaultCommission struct {
	Commission CommissionRule `json:"commission"`
	CanWrite   bool           `json:"can_write"`
}

type commissionStore interface {
	GetCommission(context.Context, string, string) (CommissionRule, error)
}

type CommissionService struct {
	store  commissionStore
	writes WriteEntitlements
}

func NewCommissionService(store commissionStore, writes WriteEntitlements) *CommissionService {
	return &CommissionService{store: store, writes: writes}
}

func (service *CommissionService) Get(ctx context.Context, principal auth.Principal, professionalID string) (DefaultCommission, error) {
	if principal.Role != "owner" {
		return DefaultCommission{}, ErrForbidden
	}
	rule, err := service.store.GetCommission(ctx, principal.EstablishmentID, professionalID)
	if err != nil {
		return DefaultCommission{}, err
	}
	writeErr := service.writes.RequireWrite(ctx, principal.EstablishmentID)
	if writeErr != nil && !errors.Is(writeErr, entitlements.ErrReadOnly) {
		return DefaultCommission{}, writeErr
	}
	return DefaultCommission{Commission: rule, CanWrite: writeErr == nil}, nil
}
