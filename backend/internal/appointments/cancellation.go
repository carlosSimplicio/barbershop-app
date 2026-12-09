package appointments

import (
	"context"
	"errors"
	"time"

	"barbershop-app/backend/internal/entitlements"
	"github.com/google/uuid"
)

var (
	errPublicCancellationNotFound = errors.New("public appointment unavailable for cancellation")
	errCancellationDeadlinePassed = errors.New("public cancellation deadline passed")
	errCancellationVersionChanged = errors.New("public cancellation version changed")
)

type CancellationInput struct {
	AppointmentID   uuid.UUID
	NormalizedPhone string
	Version         int64
}

type cancellationStore interface {
	cancelPublicAppointment(context.Context, string, CancellationInput, scheduleAccessCheck) error
}

type CancellationService struct {
	store  cancellationStore
	quota  *CancellationRateLimit
	access *entitlements.Service
	now    func() time.Time
}

func NewCancellationService(store cancellationStore, quota *CancellationRateLimit, access *entitlements.Service, now func() time.Time) *CancellationService {
	return &CancellationService{store: store, quota: quota, access: access, now: now}
}

func (service *CancellationService) Cancel(ctx context.Context, slug, ip string, input CancellationInput) error {
	if err := service.quota.Reserve(ctx, ip); err != nil {
		return err
	}
	return service.store.cancelPublicAppointment(ctx, slug, input, func(ctx context.Context, establishmentID string, store entitlements.Store) (time.Time, error) {
		return service.access.RequireScheduleWithStore(ctx, establishmentID, store, service.now)
	})
}

func checkCancellationWindow(start, now time.Time, deadlineMinutes int32) error {
	if !start.After(now) {
		return errPublicCancellationNotFound
	}
	if beforeCustomerChangeDeadline(start, now, deadlineMinutes) {
		return errCancellationDeadlinePassed
	}
	return nil
}

func beforeCustomerChangeDeadline(start, now time.Time, deadlineMinutes int32) bool {
	// The full int32 minute range exceeds time.Duration's nanosecond range.
	seconds := int64(deadlineMinutes) * int64(time.Minute/time.Second)
	earliestStart := time.Unix(now.Unix()+seconds, int64(now.Nanosecond()))
	return start.Before(earliestStart)
}
