package entitlements

import (
	"context"
	"errors"
	"fmt"
	"time"

	db "barbershop-app/backend/db/generated"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type entitlementQueries interface {
	GetEstablishmentAccessWindows(context.Context, db.GetEstablishmentAccessWindowsParams) (db.GetEstablishmentAccessWindowsRow, error)
}

type PostgresStore struct {
	queries entitlementQueries
}

func NewPostgresStore(executor db.DBTX) *PostgresStore {
	return &PostgresStore{queries: db.New(executor)}
}

func (store *PostgresStore) GetAccessWindows(ctx context.Context, establishmentID string, right AccessRight, paidAt *time.Time) (AccessWindows, error) {
	parsedID, err := uuid.Parse(establishmentID)
	if err != nil {
		return AccessWindows{}, fmt.Errorf("parse establishment ID: %w", err)
	}
	var asOf pgtype.Timestamptz
	if paidAt != nil {
		asOf = pgtype.Timestamptz{Time: *paidAt, Valid: true}
	}
	row, err := store.queries.GetEstablishmentAccessWindows(ctx, db.GetEstablishmentAccessWindowsParams{
		EstablishmentID: pgtype.UUID{Bytes: parsedID, Valid: true}, AccessRight: string(right), PaidAt: asOf,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return AccessWindows{}, nil
	}
	if err != nil {
		return AccessWindows{}, fmt.Errorf("query establishment access windows: %w", err)
	}
	windows := AccessWindows{PaidGranted: row.PaidGranted.Valid && row.PaidGranted.Bool}
	if row.TrialStartsAt.Valid {
		windows.Trial = &AccessWindow{StartsAt: row.TrialStartsAt.Time, EndsAt: row.TrialEndsAt.Time}
	}
	if row.PaidStartsAt.Valid {
		windows.Paid = &AccessWindow{StartsAt: row.PaidStartsAt.Time, EndsAt: row.PaidEndsAt.Time}
	}
	return windows, nil
}
