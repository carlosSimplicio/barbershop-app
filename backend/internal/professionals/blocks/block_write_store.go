package blocks

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"strconv"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/entitlements"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const editConfirmationDomain = "schedule-block:edit-confirmation"

func (store *PostgresStore) Edit(ctx context.Context, principal auth.Principal, professionalID, blockID uuid.UUID, input EditInput, edit editBlock, revalidate validateWrite) (Block, error) {
	return store.withLockedBlock(ctx, principal, professionalID, blockID, revalidate,
		func(queries *db.Queries, target blockTarget, row db.LockScheduleBlockRow) (Block, error) {
			current := storedBlock(row.ID, row.StartsAt, row.EndsAt, row.Reason, row.CancelledAt)
			reference, digest, replay, err := store.editConfirmation(ctx, queries, target, row.ID, input)
			if err != nil {
				return Block{}, err
			}
			if replay {
				return current, nil
			}
			updated, changedAt, err := edit(current, row.TimeZone)
			if err != nil {
				return Block{}, err
			}
			if updated.StartsAt.Equal(current.StartsAt) && updated.EndsAt.Equal(current.EndsAt) && dbReason(updated.Reason) == row.Reason {
				if input.Impact != nil {
					return Block{}, ErrBlockChanged
				}
				return current, nil
			}
			affected, err := store.checkImpact(ctx, queries, target, impactOperation{kind: "edit", id: blockID, version: strconv.FormatInt(row.RevisionNumber, 10)}, updated, input.Impact)
			if err != nil {
				return Block{}, err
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
				ImpactReference: reference, ImpactRequestDigest: digest,
			}); err != nil {
				return Block{}, err
			}
			if err := cancelImpact(ctx, queries, principal, professionalID, blockID, affected, changedAt, input.Impact); err != nil {
				return Block{}, err
			}
			return storedBlock(result.ID, result.StartsAt, result.EndsAt, result.Reason, result.CancelledAt), nil
		})
}

func (store *PostgresStore) editConfirmation(ctx context.Context, queries *db.Queries, target blockTarget, blockID pgtype.UUID, input EditInput) (pgtype.Text, []byte, bool, error) {
	if input.Impact == nil {
		return pgtype.Text{}, nil, false, nil
	}
	reference := pgtype.Text{String: input.Impact.Reference, Valid: true}
	// Preserve the submitted fields so a replay is independent of later block changes.
	payload, err := json.Marshal([]any{input.StartsAt, input.EndsAt, input.Reason, input.Impact.Decision, input.Impact.Justification})
	if err != nil {
		return pgtype.Text{}, nil, false, err
	}
	digest := store.impactKeys.Key(editConfirmationDomain, string(payload))
	stored, err := queries.GetScheduleBlockEditConfirmation(ctx, db.GetScheduleBlockEditConfirmationParams{
		EstablishmentID: target.tenant, BlockID: blockID, ChangedBy: target.actor, ImpactReference: reference,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return reference, digest, false, nil
	}
	if err != nil {
		return pgtype.Text{}, nil, false, err
	}
	if subtle.ConstantTimeCompare(stored, digest) != 1 {
		return pgtype.Text{}, nil, false, ErrBlockChanged
	}
	return reference, digest, true, nil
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
