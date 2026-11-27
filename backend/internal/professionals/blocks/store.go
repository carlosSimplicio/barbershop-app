package blocks

import (
	"context"
	"time"

	db "barbershop-app/backend/db/generated"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool, queries: db.New(pool)}
}

func (store *PostgresStore) List(ctx context.Context, establishmentID string, professionalID uuid.UUID, input ListInput, asOf time.Time) (Page, error) {
	tenant, err := uuid.Parse(establishmentID)
	if err != nil {
		return Page{}, err
	}
	rows, err := store.queries.ListProfessionalScheduleBlocks(ctx, db.ListProfessionalScheduleBlocksParams{
		EstablishmentID: pgtype.UUID{Bytes: tenant, Valid: true},
		ProfessionalID:  pgtype.UUID{Bytes: professionalID, Valid: true},
		IncludeHistory:  input.View == HistoryView,
		AsOf:            pgtype.Timestamptz{Time: asOf, Valid: true},
		PageSize:        int32(input.Limit),
		PageOffset:      int32(input.Offset),
	})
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
		block := Block{ID: row.ID.Bytes, StartsAt: row.StartsAt.Time.UTC(), EndsAt: row.EndsAt.Time.UTC()}
		if row.Reason.Valid {
			block.Reason = &row.Reason.String
		}
		if row.CancelledAt.Valid {
			block.CancelledAt = &row.CancelledAt.Time
		}
		page.Items = append(page.Items, block)
	}
	return page, nil
}
