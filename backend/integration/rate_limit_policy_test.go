//go:build integration

package integration_test

import (
	"context"
	"testing"
	"time"

	"barbershop-app/backend/internal/platform/ratelimit"
)

func TestPostgresRateLimitScopesUseIndependentPolicies(t *testing.T) {
	resetDatabase(t)
	ctx := context.Background()
	store := ratelimit.NewPostgresStore(integrationPool)
	keys := map[string][]byte{"ip": make([]byte, 32)}
	shortPolicy := ratelimit.Policy{{Limit: 2, Window: time.Minute}}
	longPolicy := ratelimit.Policy{{Limit: 2, Window: time.Hour}}
	now := time.Date(2027, time.February, 1, 12, 0, 0, 0, time.UTC)

	check := func(scope string, policy ratelimit.Policy, at time.Time, want time.Duration) {
		t.Helper()
		events, retryAfter, err := store.ReserveRateLimitEvents(ctx, scope, policy, keys, func() time.Time { return at })
		if err != nil || retryAfter != want || (len(events) == 1) != (want == 0) {
			t.Fatalf("reserve %s at %v = events %v, retry %v, error %v. Expected retry %v",
				scope, at, events, retryAfter, err, want)
		}
	}

	check("short-window", shortPolicy, now.Add(-2*time.Minute), 0)
	check("short-window", shortPolicy, now.Add(-15*time.Second), 0)
	check("short-window", shortPolicy, now, 0)
	check("short-window", shortPolicy, now, 45*time.Second)
	check("long-window", longPolicy, now.Add(-2*time.Minute), 0)
	check("long-window", longPolicy, now, 0)
	check("long-window", longPolicy, now, 58*time.Minute)
	check("short-window", shortPolicy, now.Add(45*time.Second), 0)

	check("ordered-events", shortPolicy, now, 0)
	check("ordered-events", shortPolicy, now.Add(-15*time.Second), 0)
	check("ordered-events", shortPolicy, now, 45*time.Second)
}

func TestPostgresRateLimitDeniesExhaustedQuotaWhileWritesAreBlocked(t *testing.T) {
	resetDatabase(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	store := ratelimit.NewPostgresStore(integrationPool)
	keys := map[string][]byte{"ip": make([]byte, 32)}
	policy := ratelimit.AuthenticationPolicy()
	now := func() time.Time { return time.Date(2027, time.February, 1, 12, 0, 0, 0, time.UTC) }

	for range policy[0].Limit {
		events, retry, err := store.ReserveRateLimitEvents(ctx, "login", policy, keys, now)
		if err != nil || retry != 0 || len(events) != 1 {
			t.Fatalf("seed quota: got events %v, retry %v, error %v", events, retry, err)
		}
	}

	tx, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(ctx, "LOCK TABLE auth_login_attempts IN SHARE MODE"); err != nil {
		t.Fatal(err)
	}

	events, retry, err := store.ReserveRateLimitEvents(ctx, "login", policy, keys, now)
	if err != nil || retry != policy[0].Window || len(events) != 0 {
		t.Fatalf("deny exhausted quota: got events %v, retry %v, error %v", events, retry, err)
	}
}
