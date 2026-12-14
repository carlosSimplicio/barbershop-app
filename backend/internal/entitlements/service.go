package entitlements

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var (
	ErrReadOnly            = errors.New("establishment is read-only")
	ErrScheduleUnavailable = errors.New("establishment schedule is unavailable")
)

type AccessRight string

const (
	writeRight    AccessRight = "write"
	scheduleRight AccessRight = "public_schedule"
)

type AccessWindow struct {
	StartsAt time.Time
	EndsAt   time.Time
}

type AccessWindows struct {
	Trial       *AccessWindow
	Paid        *AccessWindow
	PaidGranted bool
}

type Store interface {
	GetAccessWindows(context.Context, string, AccessRight, *time.Time) (AccessWindows, error)
}

type Service struct {
	store Store
	now   func() time.Time
}

func NewService(store Store, now func() time.Time) *Service {
	return &Service{store: store, now: now}
}

func (service *Service) RequireWrite(ctx context.Context, establishmentID string) error {
	return service.RequireWriteWithStore(ctx, establishmentID, service.store)
}

func (service *Service) RequireWriteWithStore(ctx context.Context, establishmentID string, store Store) error {
	_, err := requireActiveAccess(ctx, establishmentID, store, service.now, writeRight, ErrReadOnly)
	return err
}

// RequireWriteAt shares a decision instant with a response that reads other data in the same snapshot.
func (service *Service) RequireWriteAt(ctx context.Context, establishmentID string, store Store, instant time.Time) error {
	_, err := requireActiveAccess(ctx, establishmentID, store, func() time.Time { return instant }, writeRight, ErrReadOnly)
	return err
}

// RequireScheduleWithStore returns the instant used to evaluate access after the entitlement snapshot.
func (service *Service) RequireScheduleWithStore(ctx context.Context, establishmentID string, store Store, clock func() time.Time) (time.Time, error) {
	return requireActiveAccess(ctx, establishmentID, store, clock, scheduleRight, ErrScheduleUnavailable)
}

func requireActiveAccess(ctx context.Context, establishmentID string, store Store, clock func() time.Time, right AccessRight, unavailable error) (time.Time, error) {
	windows, err := store.GetAccessWindows(ctx, establishmentID, right, nil)
	if err != nil {
		return time.Time{}, fmt.Errorf("get establishment access windows: %w", err)
	}

	now := clock()
	if includes(windows.Trial, now) || windows.PaidGranted && includes(windows.Paid, now) {
		return now, nil
	}
	// A newer paid period can start after this instance's decision time. Resolve the
	// period that covers the same instant using the consumer's transaction when present.
	if windows.Paid != nil && now.Before(windows.Paid.StartsAt) {
		previous, err := store.GetAccessWindows(ctx, establishmentID, right, &now)
		if err != nil {
			return time.Time{}, fmt.Errorf("get establishment paid window at decision time: %w", err)
		}
		if previous.PaidGranted && includes(previous.Paid, now) {
			return now, nil
		}
	}
	return time.Time{}, unavailable
}

func includes(window *AccessWindow, now time.Time) bool {
	return window != nil && !now.Before(window.StartsAt) && now.Before(window.EndsAt)
}
