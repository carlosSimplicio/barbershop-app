package subscriptions

import (
	"context"
	"fmt"
	"time"

	"barbershop-app/backend/internal/auth"

	"github.com/google/uuid"
)

type lifecycleStatus string

const (
	statusNone                  lifecycleStatus = "none"
	statusActive                lifecycleStatus = "active"
	statusCancellationScheduled lifecycleStatus = "cancellation_scheduled"
	statusRenewalPending        lifecycleStatus = "renewal_pending"
	statusDeclined              lifecycleStatus = "declined"
	statusExpired               lifecycleStatus = "expired"
)

type accessWindow struct {
	startsAt, endsAt time.Time
}

func (window accessWindow) includes(instant time.Time) bool {
	return !instant.Before(window.startsAt) && instant.Before(window.endsAt)
}

type contractSnapshot struct {
	id, priceID, periodID uuid.UUID
	intervalMonths        int32
	amountCents           int64
	currency, closeReason string
	autoRenew             bool
	nextRenewalAt         *time.Time
	period                accessWindow
}

type statusSnapshot struct {
	timeZone string
	trial    *accessWindow
	contract *contractSnapshot
}

type subscriptionOverview struct {
	status                        lifecycleStatus
	snapshot                      statusSnapshot
	trialActive, billingAvailable bool
	canSubscribe, canCancel       bool
	canResume                     bool
}

type StatusService struct {
	store            *PostgresStore
	billingAvailable bool
	now              func() time.Time
}

func NewStatusService(store *PostgresStore, billingAvailable bool, now func() time.Time) *StatusService {
	return &StatusService{store: store, billingAvailable: billingAvailable, now: now}
}

func (service *StatusService) read(ctx context.Context, principal auth.Principal) (subscriptionOverview, error) {
	if principal.Role != "owner" {
		return subscriptionOverview{}, errForbidden
	}
	tenantID, err := uuid.Parse(principal.EstablishmentID)
	if err != nil {
		return subscriptionOverview{}, fmt.Errorf("parse authenticated establishment: %w", err)
	}
	snapshot, err := service.store.readStatus(ctx, tenantID)
	if err != nil {
		return subscriptionOverview{}, err
	}
	return projectStatus(snapshot, service.now(), service.billingAvailable), nil
}

func projectStatus(snapshot statusSnapshot, now time.Time, billingAvailable bool) subscriptionOverview {
	result := subscriptionOverview{
		snapshot: snapshot, billingAvailable: billingAvailable,
		trialActive: snapshot.trial != nil && snapshot.trial.includes(now),
	}
	contract := snapshot.contract
	switch {
	case contract == nil:
		result.status, result.canSubscribe = statusNone, billingAvailable
	case contract.closeReason == "declined":
		result.status, result.canSubscribe = statusDeclined, billingAvailable
	case contract.period.includes(now) && contract.autoRenew:
		result.status, result.canCancel = statusActive, true
	case contract.period.includes(now):
		result.status, result.canResume = statusCancellationScheduled, true
	case contract.autoRenew:
		result.status, result.canCancel = statusRenewalPending, true
	default:
		result.status, result.canSubscribe = statusExpired, billingAvailable
	}
	return result
}
