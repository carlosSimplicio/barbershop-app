package subscriptions

import (
	"context"
	"errors"
	"time"

	db "barbershop-app/backend/db/generated"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStore struct {
	pool *pgxpool.Pool
}

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

func (store *PostgresStore) checkout(ctx context.Context, command checkoutCommand, clock func() time.Time, approve func(context.Context, ChargeRequest) error) (purchase, error) {
	var result purchase
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		queries := db.New(tx)
		tenantID := postgresUUID(command.tenantID)
		zoneName, err := queries.LockSubscriptionEstablishment(ctx, tenantID)
		if err != nil {
			return err
		}
		replay, err := queries.FindSubscriptionPurchase(ctx, db.FindSubscriptionPurchaseParams{ID: postgresUUID(command.operationID), EstablishmentID: tenantID})
		if err == nil {
			result = purchaseFromRow(replay)
			if result.priceID != command.priceID {
				return errIdempotencyConflict
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := closeExpiredContract(ctx, queries, tenantID, clock); err != nil {
			return err
		}
		price, err := queries.LockCurrentSubscriptionPrice(ctx, postgresUUID(command.priceID))
		if errors.Is(err, pgx.ErrNoRows) {
			return errSubscriptionPriceChanged
		}
		if err != nil {
			return err
		}
		location, err := time.LoadLocation(zoneName)
		if err != nil {
			return err
		}
		if err = approve(ctx, ChargeRequest{
			OperationID: command.operationID, Kind: ChargeInitial, Attempt: firstChargeAttempt,
			AmountCents: price.AmountCents, Currency: price.Currency,
		}); err != nil {
			return err
		}
		now := postgresTime(clock())
		end := postgresTime(periodEnd(now.Time, price.IntervalMonths, location))
		actorID, priceID := postgresUUID(command.actorID), postgresUUID(command.priceID)
		id, err := queries.InsertSubscription(ctx, db.InsertSubscriptionParams{
			EstablishmentID: tenantID, CreatedBy: actorID, PriceID: priceID,
			IntervalMonths: price.IntervalMonths, AmountCents: price.AmountCents, Currency: price.Currency,
			CreatedAt: now, NextAttemptAt: end,
		})
		if err != nil {
			return err
		}
		operationID := postgresUUID(command.operationID)
		if err = queries.InsertSubscriptionOperation(ctx, db.InsertSubscriptionOperationParams{
			ID: operationID, SubscriptionID: id, EstablishmentID: tenantID, Kind: string(ChargeInitial), CreatedBy: actorID, CreatedAt: now,
		}); err != nil {
			return err
		}
		if err = queries.InsertSubscriptionChargeAttempt(ctx, db.InsertSubscriptionChargeAttemptParams{
			OperationID: operationID, SubscriptionID: id, EstablishmentID: tenantID, AttemptNumber: firstChargeAttempt, Decision: string(ChargeApproved), DecidedAt: now,
		}); err != nil {
			return err
		}
		periodID, err := queries.InsertSubscriptionPeriod(ctx, db.InsertSubscriptionPeriodParams{
			SubscriptionID: id, EstablishmentID: tenantID, OperationID: operationID, StartsAt: now, EndsAt: end,
		})
		result = purchase{
			subscriptionID: id.Bytes, periodID: periodID.Bytes, priceID: command.priceID, intervalMonths: price.IntervalMonths,
			amountCents: price.AmountCents, currency: price.Currency, startsAt: now.Time, endsAt: end.Time,
		}
		return err
	})
	return result, err
}

func closeExpiredContract(ctx context.Context, queries *db.Queries, tenantID pgtype.UUID, clock func() time.Time) error {
	contract, err := queries.LockOpenSubscription(ctx, tenantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if contract.AutoRenew {
		return errSubscriptionInProgress
	}
	period, err := queries.GetLatestSubscriptionPeriod(ctx, db.GetLatestSubscriptionPeriodParams{SubscriptionID: contract.ID, EstablishmentID: tenantID})
	if err != nil {
		return err
	}
	now := postgresTime(clock())
	if now.Time.Before(period.EndsAt.Time) {
		return errSubscriptionInProgress
	}
	return queries.CloseSubscription(ctx, db.CloseSubscriptionParams{
		ID: contract.ID, EstablishmentID: tenantID, ClosedAt: now, CloseReason: pgtype.Text{String: "expired", Valid: true},
	})
}

func purchaseFromRow(row db.FindSubscriptionPurchaseRow) purchase {
	return purchase{
		subscriptionID: row.SubscriptionID.Bytes, periodID: row.PeriodID.Bytes, priceID: row.PriceID.Bytes,
		intervalMonths: row.IntervalMonths, amountCents: row.AmountCents, currency: row.Currency,
		startsAt: row.StartsAt.Time.UTC(), endsAt: row.EndsAt.Time.UTC(),
	}
}

func postgresUUID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

func postgresTime(value time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: value.UTC().Truncate(time.Microsecond), Valid: true}
}
