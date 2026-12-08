//go:build integration

package integration_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"barbershop-app/backend/internal/appointments"
	"barbershop-app/backend/internal/auth/security"
	"barbershop-app/backend/internal/platform/ratelimit"
)

func TestPostgresRateLimitScopesUseIndependentPolicies(t *testing.T) {
	resetDatabase(t)
	ctx := context.Background()
	store := ratelimit.NewPostgresStore(integrationPool)
	shortPolicy := ratelimit.Policy{{Limit: 2, Window: time.Minute}}
	longPolicy := ratelimit.Policy{{Limit: 2, Window: time.Hour}}
	now := time.Date(2027, time.February, 1, 12, 0, 0, 0, time.UTC)

	check := func(scope string, policy ratelimit.Policy, at time.Time, want time.Duration) {
		t.Helper()
		events, retryAfter, err := store.ReserveRateLimitEvents(ctx, scope, map[string]ratelimit.Bucket{"ip": {KeyHash: make([]byte, 32), Policy: policy}}, func() time.Time { return at })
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
	policy := ratelimit.AuthenticationPolicy()
	buckets := map[string]ratelimit.Bucket{"ip": {KeyHash: make([]byte, 32), Policy: policy}}
	now := func() time.Time { return time.Date(2027, time.February, 1, 12, 0, 0, 0, time.UTC) }

	for range policy[0].Limit {
		events, retry, err := store.ReserveRateLimitEvents(ctx, "login", buckets, now)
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

	events, retry, err := store.ReserveRateLimitEvents(ctx, "login", buckets, now)
	if err != nil || retry != policy[0].Window || len(events) != 0 {
		t.Fatalf("deny exhausted quota: got events %v, retry %v, error %v", events, retry, err)
	}
}

func TestPostgresLookupQuotaSharesIPAcrossSlugsAndAppliesBothWindows(t *testing.T) {
	resetDatabase(t)
	at := time.Date(2027, time.February, 1, 12, 0, 0, 0, time.UTC)
	quota := lookupQuota(t, func() time.Time { return at })
	const ip = "192.0.2.1"
	const phone = "+551123456789"
	for batch := range 6 {
		for attempt := range 10 {
			checkLookupQuota(t, quota, fmt.Sprintf("tenant-%d-%d", batch, attempt), ip, phone, 0)
		}
		want := time.Minute
		if batch == 5 {
			want = 55 * time.Minute
		}
		checkLookupQuota(t, quota, "another-tenant", ip, phone, want)
		at = at.Add(time.Minute)
	}
	checkLookupQuota(t, quota, "another-tenant", ip, phone, 54*time.Minute)
	at = at.Add(54 * time.Minute)
	checkLookupQuota(t, quota, "another-tenant", ip, phone, 0)
}

func TestPostgresLookupQuotaSharesPhoneAcrossIPsWithinOneTenant(t *testing.T) {
	resetDatabase(t)
	at := time.Date(2027, time.February, 1, 12, 0, 0, 0, time.UTC)
	quota := lookupQuota(t, func() time.Time { return at })
	const phone = "+551123456789"
	const attempts = 12
	start := make(chan struct{})
	results := make(chan error, attempts)
	var workers sync.WaitGroup
	for attempt := range attempts {
		workers.Go(func() {
			<-start
			results <- quota.Reserve(t.Context(), "one-tenant", fmt.Sprintf("192.0.2.%d", attempt+1), phone)
		})
	}
	close(start)
	workers.Wait()
	close(results)

	var admitted int
	for err := range results {
		if err == nil {
			admitted++
		} else {
			var limited ratelimit.Error
			if !errors.As(err, &limited) || limited.RetryAfter != 15*time.Minute {
				t.Fatalf("unexpected quota error: %v", err)
			}
		}
	}
	if admitted != 5 {
		t.Fatalf("admitted %d attempts, want 5", admitted)
	}
	var persisted int
	if err := integrationPool.QueryRow(t.Context(), "SELECT count(*) FROM auth_login_attempts").Scan(&persisted); err != nil || persisted != 2*admitted {
		t.Fatalf("stored %d events for %d successful requests (error %v)", persisted, admitted, err)
	}
	checkLookupQuota(t, quota, "other-tenant", "192.0.2.100", phone, 0)
	at = at.Add(15 * time.Minute)
	checkLookupQuota(t, quota, "one-tenant", "192.0.2.100", phone, 0)
}

func TestPostgresCancellationQuotaAppliesBothWindowsAndKeepsOtherOperationsAvailable(t *testing.T) {
	resetDatabase(t)
	at := time.Date(2027, time.February, 1, 12, 0, 0, 0, time.UTC)
	now := func() time.Time { return at }
	limiter := integrationRateLimiter(t)
	quota := appointments.NewCancellationRateLimit(limiter, now)
	const ip = "192.0.2.1"
	check := func(ip string, want time.Duration) {
		t.Helper()
		err := quota.Reserve(t.Context(), ip)
		var limited ratelimit.Error
		if (want == 0 && err != nil) || (want > 0 && (!errors.As(err, &limited) || limited.RetryAfter != want)) {
			t.Fatalf("cancel quota: wait %s, error %v, want wait %s", limited.RetryAfter, err, want)
		}
	}
	for batch := range 6 {
		for range 10 {
			check(ip, 0)
		}
		wait := time.Minute
		if batch == 5 {
			wait = 55 * time.Minute
		}
		check(ip, wait)
		at = at.Add(time.Minute)
	}
	check(ip, 54*time.Minute)
	check("192.0.2.2", 0)
	lookup := appointments.NewLookupRateLimit(limiter, now)
	checkLookupQuota(t, lookup, "tenant", ip, "+551123456789", 0)
	if _, err := limiter.ReserveWithClock(t.Context(), "public-appointment-creation",
		ratelimit.Policy{{Limit: 10, Window: time.Minute}}, map[string]string{"ip": ip}, now); err != nil {
		t.Fatalf("creation was blocked by cancellation quota: %v", err)
	}
	at = at.Add(54 * time.Minute)
	check(ip, 0)
}

func TestPostgresCancellationQuotaSerializesAttemptsFromTheSameIP(t *testing.T) {
	resetDatabase(t)
	at := time.Date(2027, time.February, 1, 12, 0, 0, 0, time.UTC)
	quota := appointments.NewCancellationRateLimit(integrationRateLimiter(t), func() time.Time { return at })
	const attempts = 14
	start := make(chan struct{})
	results := make(chan error, attempts)
	var workers sync.WaitGroup
	for range attempts {
		workers.Go(func() {
			<-start
			results <- quota.Reserve(t.Context(), "192.0.2.1")
		})
	}
	close(start)
	workers.Wait()
	close(results)
	var admitted int
	for err := range results {
		if err == nil {
			admitted++
			continue
		}
		var limited ratelimit.Error
		if !errors.As(err, &limited) || limited.RetryAfter != time.Minute {
			t.Fatalf("unexpected quota error: %v", err)
		}
	}
	if admitted != 10 {
		t.Fatalf("admitted %d concurrent attempts, want 10", admitted)
	}
}

func lookupQuota(t *testing.T, now func() time.Time) *appointments.LookupRateLimit {
	t.Helper()
	return appointments.NewLookupRateLimit(integrationRateLimiter(t), now)
}

func integrationRateLimiter(t *testing.T) *ratelimit.Limiter {
	t.Helper()
	keys, err := security.NewHMACSigner(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	return ratelimit.New(ratelimit.NewPostgresStore(integrationPool), keys)
}

func checkLookupQuota(t *testing.T, quota *appointments.LookupRateLimit, slug, ip, phone string, want time.Duration) {
	t.Helper()
	err := quota.Reserve(t.Context(), slug, ip, phone)
	var limited ratelimit.Error
	if (want == 0 && err != nil) || (want > 0 && (!errors.As(err, &limited) || limited.RetryAfter != want)) {
		t.Fatalf("reserve: wait %s, error %v, want wait %s", limited.RetryAfter, err, want)
	}
}
