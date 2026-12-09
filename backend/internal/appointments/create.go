package appointments

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"barbershop-app/backend/internal/clients"
	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/platform/ratelimit"

	"github.com/google/uuid"
)

const (
	creationRateScope    = "public-appointment-creation"
	creationsPerMinute   = 10
	creationDigestDomain = "public-appointment-creation:request"
)

var (
	ErrBookingNotFound   = errors.New("public booking target not found")
	ErrOperationConflict = errors.New("public appointment operation key already used")
	ErrTimeZoneChanged   = errors.New("public appointment time zone changed")
	ErrSlotUnavailable   = errors.New("public appointment slot unavailable")
	ErrNoLongerScheduled = errors.New("public appointment is no longer scheduled")
)

type BookingTerms struct {
	PriceCents      int32
	DurationMinutes int32
}

type TermsChangedError struct {
	Current       BookingTerms
	SlotAvailable bool
}

func (TermsChangedError) Error() string { return "public appointment terms changed" }

type CreateInput struct {
	OperationKey   uuid.UUID
	ServiceID      uuid.UUID
	ProfessionalID uuid.UUID
	StartsAt       time.Time
	TimeZone       string
	Expected       BookingTerms
	Client         clients.Identity
}

type Confirmation struct {
	ID               uuid.UUID
	StartsAt         time.Time
	EndsAt           time.Time
	TimeZone         string
	ServiceName      string
	ProfessionalName string
	Rescheduled      bool
	Terms            BookingTerms
}

type creationStore interface {
	createAppointment(context.Context, string, CreateInput, []byte, scheduleAccessCheck) (Confirmation, error)
}

type CreationService struct {
	store     creationStore
	rateLimit *ratelimit.Limiter
	keys      ratelimit.KeyGenerator
	access    *entitlements.Service
	now       func() time.Time
}

func NewCreationService(store creationStore, rateLimit *ratelimit.Limiter, keys ratelimit.KeyGenerator, access *entitlements.Service, now func() time.Time) *CreationService {
	return &CreationService{store: store, rateLimit: rateLimit, keys: keys, access: access, now: now}
}

func (service *CreationService) Create(ctx context.Context, slug, ip string, input CreateInput) (Confirmation, error) {
	policy := ratelimit.Policy{{Limit: creationsPerMinute, Window: time.Minute}}
	if _, err := service.rateLimit.ReserveWithClock(ctx, creationRateScope, policy, map[string]string{"ip": ip}, service.now); err != nil {
		return Confirmation{}, err
	}
	// Keep this encoding stable across releases so an existing retry still matches.
	request, err := json.Marshal([]any{input.ServiceID, input.ProfessionalID, input.StartsAt.UTC().Format(time.RFC3339Nano), input.TimeZone,
		input.Expected.PriceCents, input.Expected.DurationMinutes, input.Client.Name, input.Client.Phone})
	if err != nil {
		return Confirmation{}, err
	}
	digest := service.keys.Key(creationDigestDomain, string(request))
	return service.store.createAppointment(ctx, slug, input, digest, func(ctx context.Context, establishmentID string, store entitlements.Store) (time.Time, error) {
		return service.access.RequireScheduleWithStore(ctx, establishmentID, store, service.now)
	})
}
