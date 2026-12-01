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

type TrialWindow struct {
	StartsAt time.Time
	EndsAt   time.Time
}

type Store interface {
	GetTrialWindow(context.Context, string) (*TrialWindow, error)
}

type Service struct {
	store Store
	now   func() time.Time
}

func NewService(store Store) *Service {
	return &Service{store: store, now: time.Now}
}

func (service *Service) RequireWrite(ctx context.Context, establishmentID string) error {
	return service.RequireWriteWithStore(ctx, establishmentID, service.store)
}

func (service *Service) RequireWriteWithStore(ctx context.Context, establishmentID string, store Store) error {
	_, err := requireActiveTrial(ctx, establishmentID, store, service.now, ErrReadOnly)
	return err
}

// RequireScheduleWithStore returns the instant used to evaluate access after the trial read.
func (service *Service) RequireScheduleWithStore(ctx context.Context, establishmentID string, store Store, clock func() time.Time) (time.Time, error) {
	return requireActiveTrial(ctx, establishmentID, store, clock, ErrScheduleUnavailable)
}

func requireActiveTrial(ctx context.Context, establishmentID string, store Store, clock func() time.Time, unavailable error) (time.Time, error) {
	trial, err := store.GetTrialWindow(ctx, establishmentID)
	if err != nil {
		return time.Time{}, fmt.Errorf("get trial entitlement: %w", err)
	}
	if trial == nil {
		return time.Time{}, unavailable
	}

	now := clock()
	if now.Before(trial.StartsAt) || !now.Before(trial.EndsAt) {
		return time.Time{}, unavailable
	}
	return now, nil
}
