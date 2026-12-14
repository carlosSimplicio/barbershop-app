package subscriptions

import (
	"context"
	"errors"
	"fmt"
	"time"

	"barbershop-app/backend/internal/auth"

	"github.com/google/uuid"
)

var (
	errSubscriptionPriceChanged = errors.New("subscription price is no longer offered")
	errSubscriptionInProgress   = errors.New("subscription is current or awaiting renewal")
	errIdempotencyConflict      = errors.New("purchase operation was used for different terms")
	errBillingUnavailable       = errors.New("subscription billing is unavailable")
)

const firstChargeAttempt = 1

type checkoutInput struct {
	priceID, operationKey uuid.UUID
}

type checkoutCommand struct {
	tenantID, actorID, priceID, operationID uuid.UUID
}

type purchase struct {
	subscriptionID, periodID, priceID uuid.UUID
	intervalMonths                    int32
	amountCents                       int64
	currency                          string
	startsAt, endsAt                  time.Time
}

type CheckoutService struct {
	store   *PostgresStore
	billing BillingGateway
	now     func() time.Time
}

func NewCheckoutService(store *PostgresStore, billing BillingGateway, now func() time.Time) *CheckoutService {
	return &CheckoutService{store: store, billing: billing, now: now}
}

func (service *CheckoutService) checkout(ctx context.Context, principal auth.Principal, input checkoutInput) (purchase, error) {
	if principal.Role != "owner" {
		return purchase{}, errForbidden
	}
	tenantID, err := uuid.Parse(principal.EstablishmentID)
	if err != nil {
		return purchase{}, fmt.Errorf("parse authenticated establishment: %w", err)
	}
	actorID, err := uuid.Parse(principal.UserID)
	if err != nil {
		return purchase{}, fmt.Errorf("parse authenticated owner: %w", err)
	}
	// A retried transaction must send the same provider identity, even when it failed before persisting the operation.
	command := checkoutCommand{tenantID: tenantID, actorID: actorID, priceID: input.priceID, operationID: uuid.NewSHA1(tenantID, input.operationKey[:])}
	return service.store.checkout(ctx, command, service.now, service.approve)
}

func (service *CheckoutService) approve(ctx context.Context, request ChargeRequest) error {
	if service.billing == nil {
		return errBillingUnavailable
	}
	decision, err := service.billing.Charge(ctx, request)
	if err != nil || decision != ChargeApproved {
		return errBillingUnavailable
	}
	return nil
}

func periodEnd(startsAt time.Time, intervalMonths int32, location *time.Location) time.Time {
	local := startsAt.In(location)
	month := time.Date(local.Year(), local.Month()+time.Month(intervalMonths), 1, 0, 0, 0, 0, location)
	lastDay := month.AddDate(0, 1, -1).Day()
	return time.Date(month.Year(), month.Month(), min(local.Day(), lastDay), local.Hour(), local.Minute(), local.Second(), local.Nanosecond(), location).UTC()
}
