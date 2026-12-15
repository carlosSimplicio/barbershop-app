package subscriptions

import (
	"context"
	"errors"
	"time"

	db "barbershop-app/backend/db/generated"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (store *PostgresStore) processRenewal(ctx context.Context, clock func() time.Time, charge func(context.Context, ChargeRequest) ChargeDecision) (ChargeDecision, time.Duration, error) {
	var decision ChargeDecision
	var delay time.Duration
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		queries := db.New(tx)
		contract, err := queries.LockNextDueSubscription(ctx, postgresTime(clock()))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		period, err := queries.GetLatestSubscriptionPeriod(ctx, db.GetLatestSubscriptionPeriodParams{SubscriptionID: contract.ID, EstablishmentID: contract.EstablishmentID})
		if err != nil {
			return err
		}
		terms, err := queries.GetSubscriptionTerms(ctx, db.GetSubscriptionTermsParams{ID: contract.ID, EstablishmentID: contract.EstablishmentID})
		if err != nil {
			return err
		}
		location, err := time.LoadLocation(contract.TimeZone)
		if err != nil {
			return err
		}
		operationID := uuid.NewSHA1(contract.ID.Bytes, period.ID.Bytes[:])
		attempt, err := prepareRenewalAttempt(ctx, queries, contract, period.ID, postgresUUID(operationID), postgresTime(clock()))
		if err != nil {
			return err
		}
		decision = charge(ctx, ChargeRequest{
			OperationID: operationID, Kind: ChargeRenewal, Attempt: attempt, AmountCents: terms.AmountCents, Currency: terms.Currency,
		})
		now := postgresTime(clock())
		delay = now.Time.Sub(contract.NextAttemptAt.Time)
		if err = queries.InsertSubscriptionChargeAttempt(ctx, db.InsertSubscriptionChargeAttemptParams{
			OperationID: postgresUUID(operationID), SubscriptionID: contract.ID, EstablishmentID: contract.EstablishmentID,
			AttemptNumber: attempt, Decision: string(decision), DecidedAt: now,
		}); err != nil {
			return err
		}
		return recordRenewalDecision(ctx, queries, contract, postgresUUID(operationID), period.EndsAt, now, location, terms.IntervalMonths, attempt, decision)
	})
	return decision, delay, err
}

func prepareRenewalAttempt(ctx context.Context, queries *db.Queries, contract db.LockNextDueSubscriptionRow, previousPeriodID, operationID pgtype.UUID, now pgtype.Timestamptz) (int32, error) {
	previous, err := queries.GetLatestSubscriptionChargeAttempt(ctx, db.GetLatestSubscriptionChargeAttemptParams{
		OperationID: operationID, SubscriptionID: contract.ID, EstablishmentID: contract.EstablishmentID,
	})
	if !errors.Is(err, pgx.ErrNoRows) {
		return previous + 1, err
	}
	err = queries.InsertSubscriptionOperation(ctx, db.InsertSubscriptionOperationParams{
		ID: operationID, SubscriptionID: contract.ID, EstablishmentID: contract.EstablishmentID,
		Kind: string(ChargeRenewal), PreviousPeriodID: previousPeriodID, CreatedAt: now,
	})
	return firstChargeAttempt, err
}

func recordRenewalDecision(ctx context.Context, queries *db.Queries, contract db.LockNextDueSubscriptionRow, operationID pgtype.UUID, previousEnd, now pgtype.Timestamptz, location *time.Location, intervalMonths, attempt int32, decision ChargeDecision) error {
	switch decision {
	case ChargeDeclined:
		return queries.CloseSubscription(ctx, db.CloseSubscriptionParams{
			ID: contract.ID, EstablishmentID: contract.EstablishmentID, ClosedAt: now,
			CloseReason: pgtype.Text{String: "declined", Valid: true},
		})
	case ChargeApproved:
		startsAt := now
		if startsAt.Time.Before(previousEnd.Time) {
			startsAt = previousEnd
		}
		endsAt := postgresTime(periodEnd(startsAt.Time, intervalMonths, location))
		if _, err := queries.InsertSubscriptionPeriod(ctx, db.InsertSubscriptionPeriodParams{
			SubscriptionID: contract.ID, EstablishmentID: contract.EstablishmentID, OperationID: operationID, StartsAt: startsAt, EndsAt: endsAt,
		}); err != nil {
			return err
		}
		return queries.ScheduleSubscriptionAttempt(ctx, db.ScheduleSubscriptionAttemptParams{
			ID: contract.ID, EstablishmentID: contract.EstablishmentID, NextAttemptAt: endsAt,
		})
	default:
		return queries.ScheduleSubscriptionAttempt(ctx, db.ScheduleSubscriptionAttemptParams{
			ID: contract.ID, EstablishmentID: contract.EstablishmentID, NextAttemptAt: postgresTime(now.Time.Add(retryDelay(attempt))),
		})
	}
}
