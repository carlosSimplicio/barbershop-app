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
)

type ReschedulingRateLimit struct {
	limiter *ratelimit.Limiter
	now     func() time.Time
}

func NewReschedulingRateLimit(limiter *ratelimit.Limiter, now func() time.Time) *ReschedulingRateLimit {
	return &ReschedulingRateLimit{limiter: limiter, now: now}
}

func (quota *ReschedulingRateLimit) Reserve(ctx context.Context, ip string) error {
	policy := ratelimit.Policy{
		{Limit: reschedulesPerMinute, Window: time.Minute},
		{Limit: reschedulesPerHour, Window: time.Hour},
	}
	_, err := quota.limiter.ReserveWithClock(ctx, reschedulingRateScope, policy, map[string]string{"ip": ip}, quota.now)
	return err
}
