package appointments

import (
	"context"
	"time"

	"barbershop-app/backend/internal/entitlements"

	"github.com/google/uuid"
)

type BookingOptions struct {
	TimeZone string
	Services []BookableService
}

type BookableService struct {
	ID              uuid.UUID
	Name            string
	PriceCents      int32
	DurationMinutes int32
	Professionals   []BookableProfessional
}

type BookableProfessional struct {
	ID   uuid.UUID
	Name string
}

type scheduleAccessCheck func(context.Context, string, entitlements.Store) (time.Time, error)

type bookingOptionsStore interface {
	readOptions(context.Context, string, scheduleAccessCheck) (BookingOptions, error)
}

type BookingOptionsService struct {
	store  bookingOptionsStore
	access *entitlements.Service
	now    func() time.Time
}

func NewBookingOptionsService(store bookingOptionsStore, access *entitlements.Service, now func() time.Time) *BookingOptionsService {
	return &BookingOptionsService{store: store, access: access, now: now}
}

func (service *BookingOptionsService) Options(ctx context.Context, slug string) (BookingOptions, error) {
	return service.store.readOptions(ctx, slug, func(ctx context.Context, establishmentID string, store entitlements.Store) (time.Time, error) {
		return service.access.RequireScheduleWithStore(ctx, establishmentID, store, service.now)
	})
}
