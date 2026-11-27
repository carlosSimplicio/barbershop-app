package blocks

import (
	"context"
	"time"

	"barbershop-app/backend/internal/auth"
	"github.com/google/uuid"
)

type cancelBlock func(Block) (*time.Time, error)

func cancellationTime(block Block, now time.Time) (*time.Time, error) {
	switch block.statusAt(now) {
	case Cancelled:
		return nil, nil
	case Ended:
		return nil, ErrBlockReadOnly
	default:
		return &now, nil
	}
}

func (service *Service) Cancel(ctx context.Context, principal auth.Principal, professionalID, blockID uuid.UUID) (Block, error) {
	if err := service.authorizeWrite(ctx, principal, professionalID); err != nil {
		return Block{}, err
	}
	confirm := func(current Block) (*time.Time, error) {
		return cancellationTime(current, service.now().UTC().Truncate(time.Microsecond))
	}
	block, err := service.store.Cancel(ctx, principal, professionalID, blockID, confirm, service.writeCheck(principal.EstablishmentID))
	if err != nil {
		return Block{}, err
	}
	block.Status = Cancelled
	return block, nil
}
