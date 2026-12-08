package appointments

import (
	"context"
	"errors"
	"testing"
	"time"

	"barbershop-app/backend/internal/platform/ratelimit"
)

func TestReschedulingQuotaIsIndependentFromCancellation(t *testing.T) {
	limiter := ratelimit.New(exhaustedCancellationQuota{}, reschedulingQuotaKey{})
	const ip = "192.0.2.10"
	var limited ratelimit.Error
	if err := NewCancellationRateLimit(limiter, time.Now).Reserve(t.Context(), ip); !errors.As(err, &limited) {
		t.Fatalf("expected cancellation quota exhaustion, got %v", err)
	}
	if err := NewReschedulingRateLimit(limiter, time.Now).Reserve(t.Context(), ip); err != nil {
		t.Fatalf("an exhausted cancellation quota blocked rescheduling: %v", err)
	}
}

type exhaustedCancellationQuota struct{ ratelimit.Store }

func (exhaustedCancellationQuota) ReserveRateLimitEvents(_ context.Context, scope string, _ map[string]ratelimit.Bucket, _ func() time.Time) ([]int64, time.Duration, error) {
	if scope == cancellationRateScope {
		return nil, time.Minute, nil
	}
	return []int64{1}, 0, nil
}

type reschedulingQuotaKey struct{}

func (reschedulingQuotaKey) Key(scope, ip string) []byte { return []byte(scope + ":" + ip) }
