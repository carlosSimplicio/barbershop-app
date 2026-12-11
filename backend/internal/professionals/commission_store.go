package professionals

import (
	"context"
	"errors"
	"fmt"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/entitlements"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (store *PostgresStore) GetCommission(ctx context.Context, establishmentID, professionalID string) (CommissionRule, error) {
	tenant, professional, err := commissionIDs(establishmentID, professionalID)
	if err != nil {
		return CommissionRule{}, err
	}
	row, err := db.New(store.pool).GetProfessionalCommission(ctx, db.GetProfessionalCommissionParams{
		UserID: professional, EstablishmentID: tenant,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return CommissionRule{}, ErrNotFound
	}
	if err != nil {
		return CommissionRule{}, fmt.Errorf("get professional commission: %w", err)
	}
	return *CommissionRuleFromColumns(row.CommissionRateBasisPoints, row.CommissionAmountCents), nil
}

func CommissionRuleFromColumns(rate pgtype.Int4, amount pgtype.Int8) *CommissionRule {
	if rate.Valid {
		value := int64(rate.Int32)
		return &CommissionRule{Type: CommissionPercentage, RateBasisPoints: &value}
	}
	if amount.Valid {
		return &CommissionRule{Type: CommissionFixed, AmountCents: &amount.Int64}
	}
	return nil
}

func (store *PostgresStore) SetCommission(ctx context.Context, establishmentID, professionalID string, rule CommissionRule, requireWrite func(context.Context, entitlements.Store) error) (CommissionRule, error) {
	tenant, professional, err := commissionIDs(establishmentID, professionalID)
	if err != nil {
		return CommissionRule{}, err
	}
	transaction, err := store.pool.Begin(ctx)
	if err != nil {
		return CommissionRule{}, err
	}
	defer transaction.Rollback(ctx)
	queries := db.New(transaction)
	// Keep the rule stable from the appointment's recorded completion time until commit.
	if _, err := queries.LockProfessionalUser(ctx, db.LockProfessionalUserParams{ID: professional, EstablishmentID: tenant}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CommissionRule{}, ErrNotFound
		}
		return CommissionRule{}, err
	}
	current, err := queries.LockProfessionalCommission(ctx, db.LockProfessionalCommissionParams{
		UserID: professional, EstablishmentID: tenant,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return CommissionRule{}, ErrNotFound
	}
	if err != nil {
		return CommissionRule{}, err
	}

	// Evaluate entitlement after acquiring the profile lock so a queued write
	// cannot proceed if access expired while it waited.
	if err := requireWrite(ctx, entitlements.NewPostgresStore(transaction)); err != nil {
		return CommissionRule{}, err
	}
	rate, amount := CommissionColumns(&rule)
	confirmedRate, confirmedAmount := current.CommissionRateBasisPoints, current.CommissionAmountCents
	if rate != confirmedRate || amount != confirmedAmount {
		updated, err := queries.SetProfessionalCommission(ctx, db.SetProfessionalCommissionParams{
			UserID: professional, EstablishmentID: tenant, CommissionRateBasisPoints: rate, CommissionAmountCents: amount,
		})
		if err != nil {
			return CommissionRule{}, err
		}
		confirmedRate, confirmedAmount = updated.CommissionRateBasisPoints, updated.CommissionAmountCents
	}
	if err := transaction.Commit(ctx); err != nil {
		return CommissionRule{}, err
	}
	return *CommissionRuleFromColumns(confirmedRate, confirmedAmount), nil
}

func commissionIDs(establishmentID, professionalID string) (pgtype.UUID, pgtype.UUID, error) {
	tenant, err := uuid.Parse(establishmentID)
	if err != nil {
		return pgtype.UUID{}, pgtype.UUID{}, fmt.Errorf("parse establishment ID: %w", err)
	}
	professional, err := uuid.Parse(professionalID)
	if err != nil {
		return pgtype.UUID{}, pgtype.UUID{}, ErrNotFound
	}
	return pgtype.UUID{Bytes: tenant, Valid: true}, pgtype.UUID{Bytes: professional, Valid: true}, nil
}

func CommissionColumns(rule *CommissionRule) (pgtype.Int4, pgtype.Int8) {
	if rule == nil {
		return pgtype.Int4{}, pgtype.Int8{}
	}
	if rule.RateBasisPoints != nil {
		return pgtype.Int4{Int32: int32(*rule.RateBasisPoints), Valid: true}, pgtype.Int8{}
	}
	return pgtype.Int4{}, pgtype.Int8{Int64: *rule.AmountCents, Valid: true}
}
