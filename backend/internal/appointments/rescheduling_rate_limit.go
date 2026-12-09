package appointments

import (
	"context"
	"time"

	"barbershop-app/backend/internal/platform/ratelimit"
)

const (
	reschedulingRateScope = "public-appointment-rescheduling"
	reschedulesPerMinute  = 10
	reschedulesPerHour    = 60

	// Browsing dates and professionals must not consume the budget of the
	// confirmation, so slot lookups use a scope of their own with the same
	// per-minute allowance as the public availability route.
	reschedulingAvailabilityRateScope        = "public-appointment-rescheduling-availability"
	reschedulingAvailabilityLookupsPerMinute = 60
)

type ReschedulingRateLimit struct {
	limiter *ratelimit.Limiter
	now     func() time.Time
}

func NewReschedulingRateLimit(limiter *ratelimit.Limiter, now func() time.Time) *ReschedulingRateLimit {
	return &ReschedulingRateLimit{limiter: limiter, now: now}
}

// Reserve counts option reads and confirmations.
func (quota *ReschedulingRateLimit) Reserve(ctx context.Context, ip string) error {
	return quota.reserve(ctx, reschedulingRateScope, ratelimit.Policy{
		{Limit: reschedulesPerMinute, Window: time.Minute},
		{Limit: reschedulesPerHour, Window: time.Hour},
	}, ip)
}

// ReserveAvailability counts slot lookups made while choosing the new time.
func (quota *ReschedulingRateLimit) ReserveAvailability(ctx context.Context, ip string) error {
	return quota.reserve(ctx, reschedulingAvailabilityRateScope, ratelimit.Policy{
		{Limit: reschedulingAvailabilityLookupsPerMinute, Window: time.Minute},
	}, ip)
}

func (quota *ReschedulingRateLimit) reserve(ctx context.Context, scope string, policy ratelimit.Policy, ip string) error {
	_, err := quota.limiter.ReserveWithClock(ctx, scope, policy, map[string]string{"ip": ip}, quota.now)
	return err
}
