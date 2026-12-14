package entitlements

import (
	"context"
	"errors"
	"testing"
	"time"
)

const testEstablishmentID = "018f47d2-e886-7f1c-8e8d-8b38eaf16464"

func TestRequireWriteUsesActiveTrialWindow(t *testing.T) {
	startsAt := time.Date(2026, time.October, 22, 12, 0, 0, 0, time.UTC)
	endsAt := startsAt.Add(14 * 24 * time.Hour)

	tests := []struct {
		name    string
		trial   *AccessWindow
		now     time.Time
		allowed bool
	}{
		{name: "no trial", now: startsAt},
		{name: "before start", trial: &AccessWindow{StartsAt: startsAt, EndsAt: endsAt}, now: startsAt.Add(-time.Nanosecond)},
		{name: "at start", trial: &AccessWindow{StartsAt: startsAt, EndsAt: endsAt}, now: startsAt, allowed: true},
		{name: "before end", trial: &AccessWindow{StartsAt: startsAt, EndsAt: endsAt}, now: endsAt.Add(-time.Nanosecond), allowed: true},
		{name: "at end", trial: &AccessWindow{StartsAt: startsAt, EndsAt: endsAt}, now: endsAt},
		{name: "after end", trial: &AccessWindow{StartsAt: startsAt, EndsAt: endsAt}, now: endsAt.Add(time.Nanosecond)},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			store := &accessStoreStub{trial: test.trial}
			service := NewService(store, func() time.Time { return test.now })

			err := service.RequireWrite(context.Background(), testEstablishmentID)
			if test.allowed && err != nil {
				t.Fatalf("active trial refused write: %v", err)
			}
			if !test.allowed && !errors.Is(err, ErrReadOnly) {
				t.Fatalf("inactive trial error = %v, want ErrReadOnly", err)
			}
			if store.establishmentID != testEstablishmentID {
				t.Fatalf("queried establishment = %q", store.establishmentID)
			}
		})
	}
}

func TestRequireWriteFailsClosedWhenTrialLookupFails(t *testing.T) {
	lookupErr := errors.New("database unavailable")
	service := NewService(&accessStoreStub{err: lookupErr}, time.Now)

	err := service.RequireWrite(context.Background(), testEstablishmentID)
	if !errors.Is(err, lookupErr) {
		t.Fatalf("lookup error = %v, want database failure", err)
	}
}

func TestRequireWriteWithStoreUsesTheConfiguredClockAndAlternateStore(t *testing.T) {
	const oneHour = time.Hour
	now := time.Date(2026, time.October, 22, 12, 0, 0, 0, time.UTC)
	defaultStore := &accessStoreStub{trial: &AccessWindow{StartsAt: now.Add(-oneHour), EndsAt: now.Add(oneHour)}}
	transactionStore := &accessStoreStub{trial: &AccessWindow{StartsAt: now.Add(-oneHour), EndsAt: now}}
	service := NewService(defaultStore, func() time.Time { return now })

	ctx := context.Background()
	if err := service.RequireWriteWithStore(ctx, testEstablishmentID, transactionStore); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("transactional write error = %v, want ErrReadOnly", err)
	}
	if transactionStore.establishmentID != testEstablishmentID || defaultStore.establishmentID != "" {
		t.Fatal("transactional write must query only the supplied store")
	}
	if err := service.RequireWrite(ctx, testEstablishmentID); err != nil {
		t.Fatalf("ordinary write error = %v, want active trial", err)
	}
}

func TestEntitlementsKeepOverlappingTrialAndPaidWindowsIndependent(t *testing.T) {
	now := time.Date(2027, time.January, 4, 12, 0, 0, 0, time.UTC)
	paid := &AccessWindow{StartsAt: now, EndsAt: now.Add(time.Hour)}
	trial := &AccessWindow{StartsAt: now.Add(-time.Hour), EndsAt: now.Add(30 * time.Minute)}
	store := &accessStoreStub{trial: trial, paid: paid}
	service := NewService(store, func() time.Time { return now })
	for _, moment := range []time.Time{trial.StartsAt, paid.StartsAt, trial.EndsAt, paid.EndsAt.Add(-time.Nanosecond)} {
		now = moment
		if err := service.RequireWrite(t.Context(), testEstablishmentID); err != nil || store.right != writeRight {
			t.Fatalf("write was refused at %v: %v", now, err)
		}
		decisionAt, err := service.RequireScheduleWithStore(t.Context(), testEstablishmentID, store, func() time.Time { return now })
		if err != nil || store.right != scheduleRight || !decisionAt.Equal(now) {
			t.Fatalf("agenda was refused at %v: %v", now, err)
		}
	}
	now = paid.EndsAt
	if err := service.RequireWrite(t.Context(), testEstablishmentID); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("write after both periods ended: %v", err)
	}
}

type accessStoreStub struct {
	establishmentID string
	trial, paid     *AccessWindow
	right           AccessRight
	err             error
}

func (stub *accessStoreStub) GetAccessWindows(_ context.Context, establishmentID string, right AccessRight, _ *time.Time) (AccessWindows, error) {
	stub.establishmentID = establishmentID
	stub.right = right
	return AccessWindows{Trial: stub.trial, Paid: stub.paid, PaidGranted: stub.paid != nil}, stub.err
}
