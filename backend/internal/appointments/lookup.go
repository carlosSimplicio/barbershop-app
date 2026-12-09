package appointments

import (
	"context"
	"errors"
	"time"

	"barbershop-app/backend/internal/platform/ratelimit"

	"github.com/google/uuid"
)

const lookupPageSize = 20

var errInvalidLookupRequest = errors.New("invalid public appointment lookup request")

// LookupInput carries the validated request body of a public lookup.
type LookupInput struct {
	NormalizedPhone string
	Cursor          string
}

type lookupItem struct {
	id               uuid.UUID
	version          int64
	serviceName      string
	professionalName string
	startsAt         time.Time
}

type lookupPosition struct {
	startsAt time.Time
	id       uuid.UUID
}

type lookupPage struct {
	timeZone     string
	appointments []lookupItem
	nextCursor   *string
}

type lookupStore interface {
	readLookup(context.Context, string, string, lookupPosition, func() time.Time) (lookupPage, error)
}

type LookupService struct {
	store lookupStore
	quota *LookupRateLimit
	keys  ratelimit.KeyGenerator
	now   func() time.Time
}

func NewLookupService(store lookupStore, quota *LookupRateLimit, keys ratelimit.KeyGenerator, now func() time.Time) *LookupService {
	return &LookupService{store: store, quota: quota, keys: keys, now: now}
}

func (service *LookupService) Lookup(ctx context.Context, slug, ip string, input LookupInput) (lookupPage, error) {
	position, err := service.decodeLookupCursor(slug, input.NormalizedPhone, input.Cursor)
	if err != nil {
		return lookupPage{}, err
	}
	if err := service.quota.Reserve(ctx, slug, ip, input.NormalizedPhone); err != nil {
		return lookupPage{}, err
	}
	page, err := service.store.readLookup(ctx, slug, input.NormalizedPhone, position, service.now)
	if err != nil {
		return lookupPage{}, err
	}
	if len(page.appointments) > lookupPageSize {
		page.appointments = page.appointments[:lookupPageSize]
		last := page.appointments[lookupPageSize-1]
		cursor := service.encodeLookupCursor(slug, input.NormalizedPhone, lookupPosition{startsAt: last.startsAt, id: last.id})
		page.nextCursor = &cursor
	}
	return page, nil
}
