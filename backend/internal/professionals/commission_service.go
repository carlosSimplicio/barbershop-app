package professionals

import (
	"context"
	"errors"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/entitlements"
)

var ErrInvalidCommission = errors.New("invalid commission rule")

type DefaultCommission struct {
	Commission CommissionRule `json:"commission"`
	CanWrite   bool           `json:"can_write"`
}

type commissionStore interface {
	GetCommission(context.Context, string, string) (CommissionRule, error)
	SetCommission(context.Context, string, string, CommissionRule, func(context.Context, entitlements.Store) error) (CommissionRule, error)
}

type CommissionEntitlements interface {
	WriteEntitlements
	RequireWriteWithStore(context.Context, string, entitlements.Store) error
}

type CommissionService struct {
	store  commissionStore
	writes CommissionEntitlements
}

func NewCommissionService(store commissionStore, writes CommissionEntitlements) *CommissionService {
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

func (service *CommissionService) Set(ctx context.Context, principal auth.Principal, professionalID string, rule *CommissionRule) (DefaultCommission, error) {
	if principal.Role != "owner" {
		return DefaultCommission{}, ErrForbidden
	}
	if rule == nil || !rule.Valid() {
		return DefaultCommission{}, ErrInvalidCommission
	}
	confirmed, err := service.store.SetCommission(ctx, principal.EstablishmentID, professionalID, *rule, func(ctx context.Context, store entitlements.Store) error {
		return service.writes.RequireWriteWithStore(ctx, principal.EstablishmentID, store)
	})
	if err != nil {
		return DefaultCommission{}, err
	}
	return DefaultCommission{Commission: confirmed, CanWrite: true}, nil
}
