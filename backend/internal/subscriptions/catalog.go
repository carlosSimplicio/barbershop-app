package subscriptions

import (
	"context"
	"errors"

	"barbershop-app/backend/internal/auth"

	"github.com/google/uuid"
)

var errForbidden = errors.New("subscription action requires an owner")

type catalogOption struct {
	PlanID         uuid.UUID
	PlanName       string
	PriceID        uuid.UUID
	IntervalMonths int32
	Currency       string
	AmountCents    int64
}

type CatalogService struct {
	store *CatalogStore
}

func NewCatalogService(store *CatalogStore) *CatalogService {
	return &CatalogService{store: store}
}

func (service *CatalogService) list(ctx context.Context, principal auth.Principal) ([]catalogOption, error) {
	if principal.Role != "owner" {
		return nil, errForbidden
	}
	return service.store.list(ctx)
}
