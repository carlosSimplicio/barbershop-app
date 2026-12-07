package blocks

import (
	"context"
	"errors"
	"time"

	"barbershop-app/backend/internal/auth"

	"github.com/google/uuid"
)

var (
	ErrBlockReadOnly = errors.New("schedule block is read-only")
	ErrBlockChanged  = errors.New("schedule block edit confirmation no longer applies")
)

type blockStartedError struct {
	currentStart time.Time
	currentEnd   time.Time
}

func (*blockStartedError) Error() string { return "schedule block has started" }

type blockChangedError struct {
	current Block
}

func (*blockChangedError) Error() string { return ErrBlockChanged.Error() }

type EditInput struct {
	StartsAt *string
	EndsAt   *string
	Reason   *string
	Impact   *ImpactConfirmation
}

func applyEdit(current Block, input EditInput, location *time.Location, now time.Time) (Block, error) {
	status := current.statusAt(now)
	if status == Ended || status == Cancelled {
		return Block{}, ErrBlockReadOnly
	}
	updated := current
	var err error
	if input.StartsAt != nil {
		updated.StartsAt, err = parseBlockTime("starts_at", *input.StartsAt, location)
		if err != nil {
			return Block{}, err
		}
		if status == Ongoing && !updated.StartsAt.Equal(current.StartsAt) {
			return Block{}, &blockStartedError{currentStart: current.StartsAt, currentEnd: current.EndsAt}
		}
		if status == Upcoming && updated.StartsAt.Before(now) {
			return Block{}, startInPast()
		}
	}
	if input.EndsAt != nil {
		updated.EndsAt, err = parseBlockTime("ends_at", *input.EndsAt, location)
		if err != nil {
			return Block{}, err
		}
	}
	if !updated.EndsAt.After(updated.StartsAt) || !updated.EndsAt.After(now) {
		return Block{}, invalidEnd()
	}
	if input.Reason != nil {
		updated.Reason, err = normalizeReason(*input.Reason)
		if err != nil {
			return Block{}, err
		}
	}
	return updated, nil
}

type editBlock func(Block, string) (Block, time.Time, error)

func (service *Service) Edit(ctx context.Context, principal auth.Principal, professionalID, blockID uuid.UUID, input EditInput) (Block, error) {
	if err := service.authorizeWrite(ctx, principal, professionalID); err != nil {
		return Block{}, err
	}
	if err := validateImpactConfirmation(input.Impact, true); err != nil {
		return Block{}, err
	}
	edit := func(current Block, zone string) (Block, time.Time, error) {
		location, err := time.LoadLocation(zone)
		if err != nil {
			return Block{}, time.Time{}, err
		}
		now := service.now().UTC().Truncate(time.Microsecond)
		updated, err := applyEdit(current, input, location, now)
		return updated, now, err
	}
	block, err := service.store.Edit(ctx, principal, professionalID, blockID, input, edit, service.writeCheck(principal.EstablishmentID))
	if errors.Is(err, ErrBlockChanged) {
		block.Status = block.statusAt(service.now())
		return Block{}, &blockChangedError{current: block}
	}
	if err != nil {
		return Block{}, err
	}
	block.Status = block.statusAt(service.now())
	return block, nil
}
