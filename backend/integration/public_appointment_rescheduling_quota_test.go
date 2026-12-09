//go:build integration

package integration_test

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"barbershop-app/backend/internal/appointments"
	"barbershop-app/backend/internal/auth/security"
	"barbershop-app/backend/internal/platform/ratelimit"
)

func TestReschedulingQuotaEnforcesBothWindowsAndKeepsOtherQuotasAvailable(t *testing.T) {
	resetDatabase(t)
	ctx := t.Context()
	keys, err := security.NewHMACSigner(bytes.Repeat([]byte{0x42}, 32))
	if err != nil {
		t.Fatal(err)
	}
	limiter := ratelimit.New(ratelimit.NewPostgresStore(integrationPool), keys)
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	now := start
	clock := func() time.Time { return now }
	quota := appointments.NewReschedulingRateLimit(limiter, clock)
	const ip = "192.0.2.10"
	const attempts = 12
	results := make(chan error, attempts)
	for range attempts {
		go func() { results <- quota.Reserve(ctx, ip) }()
	}
	successes := 0
	for range attempts {
		err := <-results
		if err == nil {
			successes++
			continue
		}
		assertReschedulingRetryAfter(t, err, time.Minute)
	}
	if successes != 10 {
		t.Fatalf("accepted %d concurrent attempts, want 10", successes)
	}
	for minute := 1; minute <= 5; minute++ {
		now = start.Add(time.Duration(minute) * time.Minute)
		for range 10 {
			if err := quota.Reserve(ctx, ip); err != nil {
				t.Fatal(err)
			}
		}
	}
	now = start.Add(6 * time.Minute)
	assertReschedulingRetryAfter(t, quota.Reserve(ctx, ip), 54*time.Minute)
	if err := appointments.NewCancellationRateLimit(limiter, clock).Reserve(ctx, ip); err != nil {
		t.Fatalf("rescheduling quota prevented cancellation: %v", err)
	}
	for range 60 {
		if err := quota.ReserveAvailability(ctx, ip); err != nil {
			t.Fatalf("rescheduling quota prevented slot lookups: %v", err)
		}
	}
	assertReschedulingRetryAfter(t, quota.ReserveAvailability(ctx, ip), time.Minute)
	if err := quota.Reserve(ctx, "192.0.2.11"); err != nil {
		t.Fatalf("quota for a different IP was blocked: %v", err)
	}
	now = start.Add(time.Hour)
	if err := quota.Reserve(ctx, ip); err != nil {
		t.Fatalf("minute and hour windows reopened: %v", err)
	}
}

func assertReschedulingRetryAfter(t *testing.T, err error, want time.Duration) {
	t.Helper()
	var limited ratelimit.Error
	if !errors.As(err, &limited) || limited.RetryAfter != want {
		t.Fatalf("Reserve() = %v, want retry after %s", err, want)
	}
}
