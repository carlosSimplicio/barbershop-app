//go:build integration

package integration_test

import (
	"context"
	"strings"
	"testing"
	"time"

	db "barbershop-app/backend/db/generated"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pressly/goose/v3"
)

func TestSubscriptionsSchemaPreservesTenantPeriodsAndHistory(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	pool, database, directory := newMigrationTestDatabase(t, ctx)
	if err := goose.UpToContext(ctx, database, directory, 38); err != nil {
		t.Fatal(err)
	}
	createOwner := func() (uuid.UUID, uuid.UUID) {
		t.Helper()
		tenant, owner := uuid.New(), uuid.New()
		if _, err := pool.Exec(ctx, `INSERT INTO establishments (id, name, slug, time_zone)
			VALUES ($1, 'Loja fictícia', $2, 'America/Sao_Paulo')`, tenant, tenant.String()); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO users (id, establishment_id, email, normalized_email, role)
			VALUES ($1, $2, $3, $3, 'owner')`, owner, tenant, owner.String()+"@example.test"); err != nil {
			t.Fatal(err)
		}
		return tenant, owner
	}
	tenant, owner := createOwner()
	otherTenant, otherOwner := createOwner()
	if err := goose.UpToContext(ctx, database, directory, 39); err != nil {
		t.Fatal(err)
	}
	var priceID uuid.UUID
	if err := pool.QueryRow(ctx, "SELECT id FROM subscription_plan_prices WHERE amount_cents = 2000").Scan(&priceID); err != nil {
		t.Fatal(err)
	}
	const insertSubscription = `/* SubscriptionConcurrentInsert */ INSERT INTO subscriptions
		(id, establishment_id, created_by, price_id, interval_months, amount_cents, currency, created_at)
		VALUES ($1, $2, $3, $4, 1, 2000, 'BRL', $5)`
	start := time.Date(2030, time.January, 1, 12, 0, 0, 0, time.UTC)
	subscriptionID := uuid.New()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, insertSubscription, subscriptionID, tenant, owner, priceID, start); err != nil {
		t.Fatal(err)
	}
	duplicate := make(chan error, 1)
	go func() {
		_, err := pool.Exec(ctx, insertSubscription, uuid.New(), tenant, owner, priceID, start)
		duplicate <- err
	}()
	waitForBlockedDatabaseQuery(t, ctx, "SubscriptionConcurrentInsert")
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	assertAppointmentDatabaseError(t, <-duplicate, "23505")
	_, err = pool.Exec(ctx, insertSubscription, uuid.New(), otherTenant, owner, priceID, start)
	assertAppointmentDatabaseError(t, err, "23503")
	const insertOperation = `INSERT INTO subscription_operations
		(id, subscription_id, establishment_id, kind, created_by, created_at)
		VALUES ($1, $2, $3, 'initial', $4, $5)`
	operationID := uuid.New()
	_, err = pool.Exec(ctx, insertOperation, uuid.New(), subscriptionID, otherTenant, otherOwner, start)
	assertAppointmentDatabaseError(t, err, "23503")
	if _, err := pool.Exec(ctx, insertOperation, operationID, subscriptionID, tenant, owner, start); err != nil {
		t.Fatal(err)
	}
	const insertPeriod = `INSERT INTO subscription_periods
		(subscription_id, establishment_id, operation_id, starts_at, ends_at) VALUES ($1, $2, $3, $4, $5)`
	end := start.AddDate(0, 1, 0)
	if _, err := pool.Exec(ctx, insertPeriod, subscriptionID, tenant, operationID, start, end); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, insertPeriod, subscriptionID, tenant, operationID, end, end.AddDate(0, 1, 0))
	assertAppointmentDatabaseError(t, err, "23505")
	if _, err := pool.Exec(ctx, `UPDATE subscriptions SET auto_renew = false, closed_at = $2, close_reason = 'expired' WHERE id = $1`, subscriptionID, end); err != nil {
		t.Fatal(err)
	}
	newSubscription, newOperation := uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, insertSubscription, newSubscription, tenant, owner, priceID, end); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, insertOperation, newOperation, newSubscription, tenant, owner, end); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, insertPeriod, newSubscription, tenant, newOperation, end.Add(-time.Second), end.AddDate(0, 1, 0))
	assertAppointmentDatabaseError(t, err, "23P01")
	if _, err := pool.Exec(ctx, insertPeriod, newSubscription, tenant, newOperation, end, end.AddDate(0, 1, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE subscription_plan_prices SET current = false WHERE id = $1", priceID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO subscription_plan_prices (option_id, version, currency, amount_cents, current)
		SELECT option_id, version + 1, currency, 2500, true FROM subscription_plan_prices WHERE id = $1`, priceID); err != nil {
		t.Fatal(err)
	}
	terms, err := db.New(pool).GetSubscriptionTerms(ctx, db.GetSubscriptionTermsParams{
		ID: pgtype.UUID{Bytes: subscriptionID, Valid: true}, EstablishmentID: pgtype.UUID{Bytes: tenant, Valid: true},
	})
	if err != nil || uuid.UUID(terms.PriceID.Bytes) != priceID || terms.AmountCents != 2000 || terms.IntervalMonths != 1 || terms.Currency != "BRL" {
		t.Fatalf("contracted terms did not survive catalog change: %+v %v", terms, err)
	}
	if err := goose.DownContext(ctx, database, directory); err == nil || !strings.Contains(err.Error(), "cannot roll back subscription history") {
		t.Fatalf("rollback should preserve existing contracts: %v", err)
	}
}
