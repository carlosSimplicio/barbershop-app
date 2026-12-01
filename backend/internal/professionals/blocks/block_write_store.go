package blocks

import (
	"context"
	"errors"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/entitlements"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (store *PostgresStore) Edit(ctx context.Context, principal auth.Principal, professionalID, blockID uuid.UUID, edit editBlock, revalidate validateWrite) (Block, error) {
	return store.withLockedBlock(ctx, principal, professionalID, blockID, revalidate,
		func(queries *db.Queries, target blockTarget, row db.LockScheduleBlockRow) (Block, error) {
			current := storedBlock(row.ID, row.StartsAt, row.EndsAt, row.Reason, row.CancelledAt)
			updated, changedAt, err := edit(current, row.TimeZone)
			if err != nil {
				return Block{}, err
			}
			if updated.StartsAt.Equal(current.StartsAt) && updated.EndsAt.Equal(current.EndsAt) && dbReason(updated.Reason) == row.Reason {
				return current, nil
			}

			result, err := queries.UpdateScheduleBlock(ctx, db.UpdateScheduleBlockParams{
				EstablishmentID: target.tenant, ProfessionalID: target.professional, ID: row.ID,
				StartsAt: dbTime(updated.StartsAt), EndsAt: dbTime(updated.EndsAt), Reason: dbReason(updated.Reason),
			})
			if err != nil {
				return Block{}, err
			}
			if err := queries.InsertScheduleBlockRevision(ctx, db.InsertScheduleBlockRevisionParams{
				EstablishmentID: target.tenant, BlockID: row.ID,
				ChangedBy: target.actor, ChangedAt: dbTime(changedAt),
				PreviousStartsAt: row.StartsAt, PreviousEndsAt: row.EndsAt, PreviousReason: row.Reason,
				StartsAt: result.StartsAt, EndsAt: result.EndsAt, Reason: result.Reason,
			}); err != nil {
				return Block{}, err
			}
			return storedBlock(result.ID, result.StartsAt, result.EndsAt, result.Reason, result.CancelledAt), nil
		})
}

func (store *PostgresStore) Cancel(ctx context.Context, principal auth.Principal, professionalID, blockID uuid.UUID, cancel cancelBlock, revalidate validateWrite) (Block, error) {
	return store.withLockedBlock(ctx, principal, professionalID, blockID, revalidate,
		func(queries *db.Queries, target blockTarget, row db.LockScheduleBlockRow) (Block, error) {
			current := storedBlock(row.ID, row.StartsAt, row.EndsAt, row.Reason, row.CancelledAt)
			cancelledAt, err := cancel(current)
			if err != nil {
				return Block{}, err
			}
			if cancelledAt == nil {
				return current, nil
			}
			result, err := queries.CancelScheduleBlock(ctx, db.CancelScheduleBlockParams{
				EstablishmentID: target.tenant, ProfessionalID: target.professional, ID: row.ID,
				CancelledAt: dbTime(*cancelledAt), CancelledBy: target.actor,
			})
			if err != nil {
				return Block{}, err
			}
			return storedBlock(result.ID, result.StartsAt, result.EndsAt, result.Reason, result.CancelledAt), nil
		})
}

func (store *PostgresStore) withLockedBlock(ctx context.Context, principal auth.Principal, professionalID, blockID uuid.UUID, revalidate validateWrite, apply func(*db.Queries, blockTarget, db.LockScheduleBlockRow) (Block, error)) (Block, error) {
	transaction, err := store.pool.Begin(ctx)
	if err != nil {
		return Block{}, err
	}
	defer transaction.Rollback(ctx)
	queries := store.queries.WithTx(transaction)
	target, err := lockBlockTarget(ctx, queries, principal, professionalID)
	if err != nil {
		return Block{}, err
	}
	row, err := queries.LockScheduleBlock(ctx, db.LockScheduleBlockParams{
		EstablishmentID: target.tenant, ProfessionalID: target.professional, ID: dbUUID(blockID),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Block{}, ErrNotFound
	}
	if err != nil {
		return Block{}, err
	}
	entitlementStore := entitlements.NewPostgresStore(transaction)
	if err := revalidate(ctx, entitlementStore); err != nil {
		return Block{}, err
	}
	block, err := apply(queries, target, row)
	if err != nil {
		return Block{}, err
	}
	if err := revalidate(ctx, entitlementStore); err != nil {
		return Block{}, err
	}
	if err := transaction.Commit(ctx); err != nil {
		return Block{}, err
	}
	return block, nil
}
