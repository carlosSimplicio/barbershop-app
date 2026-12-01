package availability

import (
	"context"
	"errors"
	"time"

	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/platform/ratelimit"
	"barbershop-app/backend/internal/professionals/schedule"

	"github.com/google/uuid"
)

const (
	rateLimitScope    = "public-availability"
	requestsPerMinute = 60
)

var ErrNotFound = errors.New("public availability not found")

type Query struct {
	Slug           string
	ServiceID      uuid.UUID
	ProfessionalID uuid.UUID
	Date           time.Time
}

type Day struct {
	TimeZone string
	Slots    []Slot
}

type dayData struct {
	location   *time.Location
	candidates []Slot
	periods    []schedule.Period
	blocks     []Slot
}

type scheduleAccessCheck func(context.Context, string, entitlements.Store) error

type dayStore interface {
	readDay(context.Context, Query, time.Time, scheduleAccessCheck) (dayData, error)
}

type Service struct {
	store     dayStore
	rateLimit *ratelimit.Limiter
	access    *entitlements.Service
	now       func() time.Time
}

func NewService(store dayStore, rateLimit *ratelimit.Limiter, access *entitlements.Service, now func() time.Time) *Service {
	return &Service{store: store, rateLimit: rateLimit, access: access, now: now}
}

func (service *Service) Find(ctx context.Context, query Query, ip string) (Day, error) {
	policy := ratelimit.Policy{{Limit: requestsPerMinute, Window: time.Minute}}
	if _, err := service.rateLimit.Reserve(ctx, rateLimitScope, policy, map[string]string{"ip": ip}, service.now()); err != nil {
		return Day{}, err
	}
	at := service.now()
	data, err := service.store.readDay(ctx, query, at, func(ctx context.Context, establishmentID string, store entitlements.Store) error {
		return service.access.RequireScheduleWithStore(ctx, establishmentID, store, at)
	})
	if err != nil {
		return Day{}, err
	}
	return Day{
		TimeZone: data.location.String(),
		Slots:    calculateSlots(data.candidates, data.periods, data.blocks, data.location),
	}, nil
}
