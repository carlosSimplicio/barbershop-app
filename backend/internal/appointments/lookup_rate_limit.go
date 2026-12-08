package appointments

import (
	"context"
	"time"

	"barbershop-app/backend/internal/platform/ratelimit"
)

const (
	lookupRateScope   = "public-appointment-lookup"
	lookupsPerMinute  = 10
	lookupsPerHour    = 60
	lookupsPerPhone   = 5
	lookupPhoneWindow = 15 * time.Minute
)

type LookupRateLimit struct {
	limiter *ratelimit.Limiter
	now     func() time.Time
}

func NewLookupRateLimit(limiter *ratelimit.Limiter, now func() time.Time) *LookupRateLimit {
	return &LookupRateLimit{limiter: limiter, now: now}
}

func (quota *LookupRateLimit) Reserve(ctx context.Context, slug, ip, normalizedPhone string) error {
	_, err := quota.limiter.ReserveDimensionsWithClock(ctx, lookupRateScope, map[string]ratelimit.Dimension{
		"ip": {Identifier: ip, Policy: ratelimit.Policy{
			{Limit: lookupsPerMinute, Window: time.Minute},
			{Limit: lookupsPerHour, Window: time.Hour},
		}},
		"phone": {Identifier: slug + "\x00" + normalizedPhone, Policy: ratelimit.Policy{
			{Limit: lookupsPerPhone, Window: lookupPhoneWindow},
		}},
	}, quota.now)
	return err
}
