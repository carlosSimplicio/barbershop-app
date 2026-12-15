package subscriptions

import (
	"context"
	"errors"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/entitlements"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (store *PostgresStore) readStatus(ctx context.Context, tenantID uuid.UUID, access *entitlements.Service, clock func() time.Time) (statusSnapshot, error) {
	var result statusSnapshot
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		result, err = readOverviewSnapshot(ctx, tx, tenantID, access, clock)
		return err
	})
	return result, err
}

func readOverviewSnapshot(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, access *entitlements.Service, clock func() time.Time) (statusSnapshot, error) {
	snapshot, err := readSnapshot(ctx, db.New(tx), postgresUUID(tenantID))
	if err != nil {
		return statusSnapshot{}, err
	}
	snapshot.observedAt = clock()
	err = access.RequireWriteAt(ctx, tenantID.String(), entitlements.NewPostgresStore(tx), snapshot.observedAt)
	if err != nil && !errors.Is(err, entitlements.ErrReadOnly) {
		return statusSnapshot{}, err
	}
	snapshot.canWrite = err == nil
	return snapshot, nil
}

func readSnapshot(ctx context.Context, queries *db.Queries, tenantID pgtype.UUID) (statusSnapshot, error) {
	timeZone, err := queries.GetSubscriptionEstablishmentTimeZone(ctx, tenantID)
	if err != nil {
		return statusSnapshot{}, err
	}
	snapshot := statusSnapshot{timeZone: timeZone}
	trial, err := queries.GetTrialWindowByEstablishment(ctx, tenantID)
	if err == nil {
		snapshot.trial = &accessWindow{startsAt: trial.StartsAt.Time.UTC(), endsAt: trial.EndsAt.Time.UTC()}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return statusSnapshot{}, err
	}
	contract, err := queries.GetLatestSubscription(ctx, tenantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return snapshot, nil
	}
	if err != nil {
		return statusSnapshot{}, err
	}
	period, err := queries.GetLatestSubscriptionPeriod(ctx, db.GetLatestSubscriptionPeriodParams{SubscriptionID: contract.ID, EstablishmentID: tenantID})
	if err != nil {
		return statusSnapshot{}, err
	}
	snapshot.contract = &contractSnapshot{
		id: contract.ID.Bytes, priceID: contract.PriceID.Bytes, periodID: period.ID.Bytes,
		intervalMonths: contract.IntervalMonths, amountCents: contract.AmountCents, currency: contract.Currency,
		closeReason: contract.CloseReason.String, autoRenew: contract.AutoRenew,
		period: accessWindow{startsAt: period.StartsAt.Time.UTC(), endsAt: period.EndsAt.Time.UTC()},
	}
	if contract.NextAttemptAt.Valid {
		nextRenewal := contract.NextAttemptAt.Time.UTC()
		snapshot.contract.nextRenewalAt = &nextRenewal
	}
	return snapshot, nil
}
