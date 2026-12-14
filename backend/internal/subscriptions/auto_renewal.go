package subscriptions

import (
	"context"
	"errors"
	"fmt"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/auth"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	errSubscriptionNotFound     = errors.New("subscription not found in establishment")
	errSubscriptionStateChanged = errors.New("subscription is closed or expected period changed")
)

type renewalChange struct {
	subscriptionID, periodID uuid.UUID
	enabled                  bool
}

func (service *StatusService) changeAutoRenewal(ctx context.Context, principal auth.Principal, change renewalChange) (subscriptionOverview, error) {
	tenantID, err := ownerTenantID(principal)
	if err != nil {
		return subscriptionOverview{}, err
	}
	actorID, err := uuid.Parse(principal.UserID)
	if err != nil {
		return subscriptionOverview{}, fmt.Errorf("parse authenticated owner: %w", err)
	}
	snapshot, now, err := service.store.changeAutoRenewal(ctx, tenantID, actorID, change, service.now)
	if err != nil {
		return subscriptionOverview{}, err
	}
	return projectStatus(snapshot, now, service.billingAvailable), nil
}

func (store *PostgresStore) changeAutoRenewal(ctx context.Context, tenantID, actorID uuid.UUID, change renewalChange, clock func() time.Time) (statusSnapshot, time.Time, error) {
	var snapshot statusSnapshot
	var now time.Time
	establishmentID, subscriptionID := postgresUUID(tenantID), postgresUUID(change.subscriptionID)
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		queries := db.New(tx)
		contract, err := queries.LockSubscriptionForRenewalChange(ctx, db.LockSubscriptionForRenewalChangeParams{ID: subscriptionID, EstablishmentID: establishmentID})
		if errors.Is(err, pgx.ErrNoRows) {
			return errSubscriptionNotFound
		}
		if err != nil {
			return err
		}
		period, err := queries.GetLatestSubscriptionPeriod(ctx, db.GetLatestSubscriptionPeriodParams{SubscriptionID: subscriptionID, EstablishmentID: establishmentID})
		if err != nil {
			return err
		}
		now = postgresTime(clock()).Time
		if contract.ClosedAt.Valid || uuid.UUID(period.ID.Bytes) != change.periodID {
			return errSubscriptionStateChanged
		}
		if contract.AutoRenew != change.enabled {
			var nextAttempt pgtype.Timestamptz
			if change.enabled {
				if !now.Before(period.EndsAt.Time) {
					return errSubscriptionStateChanged
				}
				nextAttempt = period.EndsAt
			}
			if err = queries.SetSubscriptionAutoRenewal(ctx, db.SetSubscriptionAutoRenewalParams{
				ID: subscriptionID, EstablishmentID: establishmentID, AutoRenew: change.enabled, NextAttemptAt: nextAttempt,
			}); err != nil {
				return err
			}
			if err = queries.RecordSubscriptionAutoRenewalChange(ctx, db.RecordSubscriptionAutoRenewalChangeParams{
				SubscriptionID: subscriptionID, EstablishmentID: establishmentID, PeriodID: period.ID,
				ChangedBy: postgresUUID(actorID), AutoRenew: change.enabled, ChangedAt: postgresTime(now),
			}); err != nil {
				return err
			}
		}
		snapshot, err = readSnapshot(ctx, queries, establishmentID)
		return err
	})
	return snapshot, now, err
}
