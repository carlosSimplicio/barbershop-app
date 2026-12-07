package blocks

import (
	"context"
	"errors"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/entitlements"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStore struct {
	pool       *pgxpool.Pool
	queries    *db.Queries
	impactKeys impactKeys
}

type blockTarget struct {
	tenant       pgtype.UUID
	professional pgtype.UUID
	actor        pgtype.UUID
}

func NewPostgresStore(pool *pgxpool.Pool, keys impactKeys) *PostgresStore {
	return &PostgresStore{pool: pool, queries: db.New(pool), impactKeys: keys}
}

func (store *PostgresStore) List(ctx context.Context, establishmentID string, professionalID uuid.UUID, input ListInput, asOf time.Time, after *pageCursor) (Page, error) {
	tenant, err := uuid.Parse(establishmentID)
	if err != nil {
		return Page{}, err
	}
	parameters := db.ListProfessionalScheduleBlocksParams{
		EstablishmentID: pgtype.UUID{Bytes: tenant, Valid: true},
		ProfessionalID:  pgtype.UUID{Bytes: professionalID, Valid: true},
		IncludeHistory:  input.View == HistoryView,
		AsOf:            pgtype.Timestamptz{Time: asOf, Valid: true},
		PageSize:        int32(input.Limit),
		PageOffset:      int32(input.Offset),
		CursorTime:      pgtype.Timestamptz{InfinityModifier: pgtype.NegativeInfinity, Valid: true},
		CursorID:        dbUUID(uuid.Nil),
	}
	if input.View == HistoryView {
		parameters.CursorTime.InfinityModifier = pgtype.Infinity
	}
	if after != nil {
		// Offsets still describe the page to callers using a cursor. Only its
		// sort key determines where the database starts seeking.
		parameters.PageOffset = 0
		parameters.CursorTime = dbTime(after.instant)
		parameters.CursorID = dbUUID(after.blockID)
	}
	// No branch can contribute more than the requested page plus skipped rows.
	parameters.CandidateLimit = int64(parameters.PageSize) + int64(parameters.PageOffset)
	rows, err := store.queries.ListProfessionalScheduleBlocks(ctx, parameters)
	if err != nil {
		return Page{}, err
	}
	if len(rows) == 0 {
		return Page{}, ErrNotFound
	}
	page := Page{TimeZone: rows[0].TimeZone, Items: make([]Block, 0, len(rows))}
	for _, row := range rows {
		// The lateral join keeps the target and its zone even for an empty page.
		if !row.ID.Valid {
			continue
		}
		page.Items = append(page.Items, storedBlock(row.ID, row.StartsAt, row.EndsAt, row.Reason, row.CancelledAt))
	}
	return page, nil
}

func storedBlock(id pgtype.UUID, start, end pgtype.Timestamptz, reason pgtype.Text, cancelledAt pgtype.Timestamptz) Block {
	block := Block{ID: id.Bytes, StartsAt: start.Time.UTC(), EndsAt: end.Time.UTC()}
	if reason.Valid {
		block.Reason = &reason.String
	}
	if cancelledAt.Valid {
		block.CancelledAt = &cancelledAt.Time
	}
	return block
}

func (store *PostgresStore) CheckTarget(ctx context.Context, establishmentID string, professionalID uuid.UUID) error {
	tenant, err := uuid.Parse(establishmentID)
	if err != nil {
		return err
	}
	return checkTarget(ctx, store.queries, dbUUID(tenant), dbUUID(professionalID))
}

func checkTarget(ctx context.Context, queries *db.Queries, tenant, professional pgtype.UUID) error {
	_, err := queries.GetProfessional(ctx, db.GetProfessionalParams{EstablishmentID: tenant, UserID: professional})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func lockBlockTarget(ctx context.Context, queries *db.Queries, principal auth.Principal, professionalID uuid.UUID) (blockTarget, error) {
	tenant, err := uuid.Parse(principal.EstablishmentID)
	if err != nil {
		return blockTarget{}, err
	}
	actor, err := uuid.Parse(principal.UserID)
	if err != nil {
		return blockTarget{}, err
	}
	target := blockTarget{tenant: dbUUID(tenant), professional: dbUUID(professionalID), actor: dbUUID(actor)}
	// Follow the same user lock order as deactivation and password changes.
	user, err := queries.LockProfessionalUser(ctx, db.LockProfessionalUserParams{EstablishmentID: target.tenant, ID: target.professional})
	if errors.Is(err, pgx.ErrNoRows) {
		return blockTarget{}, ErrNotFound
	}
	if err != nil {
		return blockTarget{}, err
	}
	if principal.Role == "professional" && (!user.Active || user.CredentialVersion != principal.CredentialVersion) {
		return blockTarget{}, ErrStalePrincipal
	}
	return target, checkTarget(ctx, queries, target.tenant, target.professional)
}

func (store *PostgresStore) Create(ctx context.Context, principal auth.Principal, professionalID uuid.UUID, input CreateInput, prepare prepareBlock, revalidate validateWrite) (Block, error) {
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
	// Settings writes take this lock before changing the zone. Hold it until the
	// new block and the first operational-data marker are committed together.
	establishment, err := queries.LockEstablishmentOperationalWrite(ctx, target.tenant)
	if err != nil {
		return Block{}, err
	}
	entitlementStore := entitlements.NewPostgresStore(transaction)
	if err := revalidate(ctx, entitlementStore); err != nil {
		return Block{}, err
	}
	if input.TimeZone != establishment.TimeZone {
		return Block{}, ErrTimeZoneChanged
	}
	existing, err := queries.FindScheduleBlockByOperation(ctx, db.FindScheduleBlockByOperationParams{
		EstablishmentID: target.tenant, ProfessionalID: target.professional, CreatedBy: target.actor, OperationKey: dbUUID(input.OperationKey),
	})
	if err == nil {
		// An earlier confirmation can be retried even after the block has started.
		return storedBlock(existing.ID, existing.StartsAt, existing.EndsAt, existing.Reason, existing.CancelledAt), transaction.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Block{}, err
	}
	block, createdAt, err := prepare(establishment.TimeZone)
	if err != nil {
		return Block{}, err
	}
	affected, err := store.checkImpact(ctx, queries, target, impactOperation{kind: "create", id: input.OperationKey}, block, input.Impact)
	if err != nil {
		return Block{}, err
	}
	inserted, err := queries.InsertScheduleBlock(ctx, db.InsertScheduleBlockParams{
		EstablishmentID: target.tenant, ProfessionalID: target.professional,
		StartsAt: dbTime(block.StartsAt), EndsAt: dbTime(block.EndsAt), Reason: dbReason(block.Reason),
		OperationKey: dbUUID(input.OperationKey), CreatedBy: target.actor, CreatedAt: dbTime(createdAt),
	})
	if err != nil {
		return Block{}, err
	}
	if err := cancelImpact(ctx, queries, principal, professionalID, inserted.ID.Bytes, affected, createdAt, input.Impact); err != nil {
		return Block{}, err
	}
	if !establishment.OperationalDataStartedAt.Valid {
		updated, err := queries.MarkEstablishmentOperationalDataStarted(ctx, db.MarkEstablishmentOperationalDataStartedParams{
			ID: target.tenant, OperationalDataStartedAt: dbTime(createdAt),
		})
		if err != nil {
			return Block{}, err
		}
		if updated != 1 {
			return Block{}, errors.New("operational marker was not updated")
		}
	}
	if err := revalidate(ctx, entitlementStore); err != nil {
		return Block{}, err
	}
	if err := transaction.Commit(ctx); err != nil {
		return Block{}, err
	}
	return storedBlock(inserted.ID, inserted.StartsAt, inserted.EndsAt, inserted.Reason, inserted.CancelledAt), nil
}

func dbUUID(id uuid.UUID) pgtype.UUID { return pgtype.UUID{Bytes: id, Valid: true} }

func dbTime(instant time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: instant, Valid: true}
}

func dbReason(reason *string) pgtype.Text {
	if reason == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *reason, Valid: true}
}
