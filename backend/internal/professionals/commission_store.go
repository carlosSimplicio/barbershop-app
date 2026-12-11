package professionals

import (
	"context"
	"errors"
	"fmt"

	db "barbershop-app/backend/db/generated"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (store *PostgresStore) GetCommission(ctx context.Context, establishmentID, professionalID string) (CommissionRule, error) {
	tenant, err := uuid.Parse(establishmentID)
	if err != nil {
		return CommissionRule{}, fmt.Errorf("parse establishment ID: %w", err)
	}
	professional, err := uuid.Parse(professionalID)
	if err != nil {
		return CommissionRule{}, ErrNotFound
	}
	row, err := db.New(store.pool).GetProfessionalCommission(ctx, db.GetProfessionalCommissionParams{
		UserID: pgtype.UUID{Bytes: professional, Valid: true}, EstablishmentID: pgtype.UUID{Bytes: tenant, Valid: true},
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return CommissionRule{}, ErrNotFound
	}
	if err != nil {
		return CommissionRule{}, fmt.Errorf("get professional commission: %w", err)
	}
	return defaultCommissionFromColumns(row.CommissionRateBasisPoints, row.CommissionAmountCents), nil
}

func defaultCommissionFromColumns(rate pgtype.Int4, amount pgtype.Int8) CommissionRule {
	// The profile constraint guarantees exactly one configured unit.
	if rate.Valid {
		value := int64(rate.Int32)
		return CommissionRule{Type: CommissionPercentage, RateBasisPoints: &value}
	}
	return CommissionRule{Type: CommissionFixed, AmountCents: &amount.Int64}
}
