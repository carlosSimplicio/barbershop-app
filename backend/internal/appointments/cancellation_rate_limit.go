package appointments

import (
	"context"
	"time"

	"barbershop-app/backend/internal/platform/ratelimit"
)

const (
	cancellationRateScope  = "public-appointment-cancellation"
	cancellationsPerMinute = 10
	cancellationsPerHour   = 60
)

type CancellationRateLimit struct {
	limiter *ratelimit.Limiter
	now     func() time.Time
}

func NewCancellationRateLimit(limiter *ratelimit.Limiter, now func() time.Time) *CancellationRateLimit {
	return &CancellationRateLimit{limiter: limiter, now: now}
}

func (quota *CancellationRateLimit) Reserve(ctx context.Context, ip string) error {
	policy := ratelimit.Policy{
		{Limit: cancellationsPerMinute, Window: time.Minute},
		{Limit: cancellationsPerHour, Window: time.Hour},
	}
	_, err := quota.limiter.ReserveWithClock(ctx, cancellationRateScope, policy, map[string]string{"ip": ip}, quota.now)
	return err
}
