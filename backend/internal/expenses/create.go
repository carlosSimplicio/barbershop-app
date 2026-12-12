package expenses

import (
	"context"
	"encoding/json"
	"time"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/platform/ratelimit"

	"github.com/google/uuid"
)

const creationDigestDomain = "expense-creation:request"

type writeCheck func(context.Context, string, entitlements.Store) error

// writeScope identifies the owner whose credential is checked again after the locks.
type writeScope struct {
	Tenant            uuid.UUID
	Actor             uuid.UUID
	CredentialVersion int64
}

type createInput struct {
	OperationKey uuid.UUID
	TimeZone     string
	Values       expenseValues
}

type expenseStore interface {
	readHistory(context.Context, uuid.UUID, historyQuery) (historyPage, error)
	changeExpense(context.Context, writeScope, expenseReference, expenseChange, func() time.Time, writeCheck) (expenseConfirmation, error)
	readExpenses(context.Context, uuid.UUID, listQuery, func() time.Time, writeCheck) (expensePage, error)
	createExpense(context.Context, writeScope, createInput, []byte, func() time.Time, writeCheck) (expenseConfirmation, error)
}

type Service struct {
	store  expenseStore
	access *entitlements.Service
	keys   ratelimit.KeyGenerator
	now    func() time.Time
}

func NewService(store expenseStore, access *entitlements.Service, keys ratelimit.KeyGenerator, now func() time.Time) *Service {
	return &Service{store: store, access: access, keys: keys, now: now}
}

func (service *Service) create(ctx context.Context, principal auth.Principal, input createInput) (expenseConfirmation, error) {
	scope, err := ownerWriteScope(principal)
	if err != nil {
		return expenseConfirmation{}, err
	}
	if input.Values, err = normalizeValues(input.Values); err != nil {
		return expenseConfirmation{}, err
	}
	var paidDate string
	if input.Values.PaidDate != nil {
		paidDate = input.Values.PaidDate.Format(time.DateOnly)
	}
	// Stable encoding and a separate domain bind a replay to the original owner and request.
	request, err := json.Marshal([]any{scope.Tenant, scope.Actor, input.Values.Description, input.Values.Category.DefaultCode, input.Values.Category.ID,
		input.Values.AmountCents, input.Values.PlannedDate.Format(time.DateOnly), paidDate, input.Values.Status, input.TimeZone})
	if err != nil {
		return expenseConfirmation{}, err
	}
	digest := service.keys.Key(creationDigestDomain, string(request))
	return service.store.createExpense(ctx, scope, input, digest, service.now, service.access.RequireWriteWithStore)
}

func ownerWriteScope(principal auth.Principal) (writeScope, error) {
	tenant, err := ownerTenant(principal)
	if err != nil {
		return writeScope{}, err
	}
	actor, err := uuid.Parse(principal.UserID)
	if err != nil {
		return writeScope{}, errForbidden
	}
	return writeScope{Tenant: tenant, Actor: actor, CredentialVersion: principal.CredentialVersion}, nil
}
