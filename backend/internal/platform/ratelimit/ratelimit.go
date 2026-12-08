package ratelimit

import (
	"context"
	"errors"
	"time"
)

type Rule struct {
	Limit  int
	Window time.Duration
}

type Policy []Rule

func AuthenticationPolicy() Policy {
	return Policy{{Limit: 5, Window: 15 * time.Minute}, {Limit: 10, Window: time.Hour}, {Limit: 20, Window: 24 * time.Hour}}
}

type Dimension struct {
	Identifier string
	Policy     Policy
}

type Bucket struct {
	KeyHash []byte
	Policy  Policy
}

type Store interface {
	ReserveRateLimitEvents(context.Context, string, map[string]Bucket, func() time.Time) ([]int64, time.Duration, error)
	ReleaseRateLimitEvents(context.Context, []int64) error
}

type KeyGenerator interface {
	Key(string, string) []byte
}

type Error struct {
	RetryAfter time.Duration
}

func (err Error) Error() string { return "rate limited" }

type Limiter struct {
	store Store
	keys  KeyGenerator
}

func New(store Store, keys KeyGenerator) *Limiter {
	return &Limiter{store: store, keys: keys}
}

type Reservation struct {
	eventIDs []int64
}

func (limiter *Limiter) Reserve(ctx context.Context, scope string, policy Policy, identifiers map[string]string, at time.Time) (*Reservation, error) {
	return limiter.ReserveWithClock(ctx, scope, policy, identifiers, func() time.Time { return at })
}

// ReserveWithClock evaluates the window at the decision under the store's locks.
func (limiter *Limiter) ReserveWithClock(ctx context.Context, scope string, policy Policy, identifiers map[string]string, now func() time.Time) (*Reservation, error) {
	dimensions := make(map[string]Dimension, len(identifiers))
	for dimension, identifier := range identifiers {
		dimensions[dimension] = Dimension{Identifier: identifier, Policy: policy}
	}
	return limiter.ReserveDimensionsWithClock(ctx, scope, dimensions, now)
}

func (limiter *Limiter) ReserveDimensionsWithClock(ctx context.Context, scope string, dimensions map[string]Dimension, now func() time.Time) (*Reservation, error) {
	buckets := make(map[string]Bucket, len(dimensions))
	for dimension, quota := range dimensions {
		buckets[dimension] = Bucket{
			KeyHash: limiter.keys.Key(keyDomain(scope, dimension), quota.Identifier),
			Policy:  quota.Policy,
		}
	}
	eventIDs, retryAfter, err := limiter.store.ReserveRateLimitEvents(ctx, scope, buckets, now)
	if err != nil {
		return nil, err
	}
	if retryAfter > 0 {
		return nil, Error{RetryAfter: retryAfter}
	}
	return &Reservation{eventIDs: eventIDs}, nil
}

func (limiter *Limiter) Release(ctx context.Context, reservation *Reservation) error {
	if reservation == nil || len(reservation.eventIDs) == 0 {
		return nil
	}
	return limiter.store.ReleaseRateLimitEvents(ctx, reservation.eventIDs)
}

func keyDomain(scope, dimension string) string {
	if scope == "login" {
		return dimension
	}
	return scope + ":" + dimension
}

func (policy Policy) maxWindow() (time.Duration, error) {
	var longest time.Duration
	for _, rule := range policy {
		if rule.Limit <= 0 || rule.Window <= 0 {
			return 0, errors.New("invalid rate limit rule")
		}
		longest = max(longest, rule.Window)
	}
	if longest == 0 {
		return 0, errors.New("empty rate limit policy")
	}
	return longest, nil
}

func retryAfter(newestFirst []time.Time, now time.Time, policy Policy) time.Duration {
	var longest time.Duration
	for _, rule := range policy {
		if len(newestFirst) >= rule.Limit {
			// The threshold event determines when a place opens. An event at
			// or before the cutoff yields no wait for this window.
			longest = max(longest, newestFirst[rule.Limit-1].Add(rule.Window).Sub(now))
		}
	}
	return longest
}
