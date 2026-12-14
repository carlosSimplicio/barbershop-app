package subscriptions

import (
	"context"
	"time"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/entitlements"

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
	timeZone   string
	trial      *accessWindow
	contract   *contractSnapshot
	observedAt time.Time
	canWrite   bool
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
	access           *entitlements.Service
	billingAvailable bool
	now              func() time.Time
}

func NewStatusService(store *PostgresStore, access *entitlements.Service, billingAvailable bool, now func() time.Time) *StatusService {
	return &StatusService{store: store, access: access, billingAvailable: billingAvailable, now: now}
}

func (service *StatusService) read(ctx context.Context, principal auth.Principal) (subscriptionOverview, error) {
	tenantID, err := ownerTenantID(principal)
	if err != nil {
		return subscriptionOverview{}, err
	}
	snapshot, err := service.store.readStatus(ctx, tenantID, service.access, service.now)
	if err != nil {
		return subscriptionOverview{}, err
	}
	return projectStatus(snapshot, service.billingAvailable), nil
}

func projectStatus(snapshot statusSnapshot, billingAvailable bool) subscriptionOverview {
	now := snapshot.observedAt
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
	case now.Before(contract.period.endsAt) && contract.autoRenew:
		result.status, result.canCancel = statusActive, true
	case now.Before(contract.period.endsAt):
		result.status, result.canResume = statusCancellationScheduled, true
	case contract.autoRenew:
		result.status, result.canCancel = statusRenewalPending, true
	default:
		result.status, result.canSubscribe = statusExpired, billingAvailable
	}
	return result
}
