package appointments

import (
	"context"
	"errors"
	"time"

	"barbershop-app/backend/internal/availability"
	"barbershop-app/backend/internal/entitlements"
	"github.com/google/uuid"
)

var (
	errReschedulingNotFound       = errors.New("public appointment unavailable for rescheduling")
	errReschedulingDeadlinePassed = errors.New("public rescheduling deadline passed")
	errReschedulingVersionChanged = errors.New("public rescheduling version changed")
)

type ReschedulingReservationInput struct {
	AppointmentID   uuid.UUID
	NormalizedPhone string
}

type ReschedulingReservation struct {
	ID, ServiceID, ProfessionalID uuid.UUID
	Version                       int64
	ServiceName, ProfessionalName string
	StartsAt, EndsAt              time.Time
	BookingTerms
}

type ReschedulingOptions struct {
	Reservation ReschedulingReservation
	Catalog     BookingOptions
}

type reschedulingDestination struct {
	ReschedulingReservationInput
	Version                   int64
	ServiceID, ProfessionalID uuid.UUID
}

type ReschedulingAvailabilityInput struct {
	reschedulingDestination
	Date time.Time
}

type ReschedulingAvailability struct {
	availability.Day
	Terms BookingTerms
}

type reschedulingStore interface {
	readReschedulingOptions(context.Context, string, ReschedulingReservationInput, scheduleAccessCheck) (ReschedulingOptions, error)
	readReschedulingAvailability(context.Context, string, ReschedulingAvailabilityInput, scheduleAccessCheck) (ReschedulingAvailability, error)
}

type ReschedulingService struct {
	store  reschedulingStore
	quota  *ReschedulingRateLimit
	access *entitlements.Service
	now    func() time.Time
}

func NewReschedulingService(store reschedulingStore, quota *ReschedulingRateLimit, access *entitlements.Service, now func() time.Time) *ReschedulingService {
	return &ReschedulingService{store: store, quota: quota, access: access, now: now}
}

func (service *ReschedulingService) Options(ctx context.Context, slug, ip string, input ReschedulingReservationInput) (ReschedulingOptions, error) {
	if err := service.quota.Reserve(ctx, ip); err != nil {
		return ReschedulingOptions{}, err
	}
	return service.store.readReschedulingOptions(ctx, slug, input, service.requireAccess)
}

func (service *ReschedulingService) requireAccess(ctx context.Context, establishmentID string, store entitlements.Store) (time.Time, error) {
	return service.access.RequireScheduleWithStore(ctx, establishmentID, store, service.now)
}

func (service *ReschedulingService) Availability(ctx context.Context, slug, ip string, input ReschedulingAvailabilityInput) (ReschedulingAvailability, error) {
	if err := service.quota.Reserve(ctx, ip); err != nil {
		return ReschedulingAvailability{}, err
	}
	return service.store.readReschedulingAvailability(ctx, slug, input, service.requireAccess)
}

func reschedulingTerms(reservation ReschedulingReservation, serviceID uuid.UUID, catalogTerms BookingTerms) BookingTerms {
	if reservation.ServiceID == serviceID {
		return reservation.BookingTerms
	}
	return catalogTerms
}

func checkReschedulingWindow(state string, startsAt, now time.Time, deadlineMinutes int32) error {
	if state != "scheduled" || !startsAt.After(now) {
		return errReschedulingNotFound
	}
	if beforeCustomerChangeDeadline(startsAt, now, deadlineMinutes) {
		return errReschedulingDeadlinePassed
	}
	return nil
}
