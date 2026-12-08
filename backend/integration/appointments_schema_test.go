//go:build integration

package integration_test

import (
	"context"
	"errors"
	"testing"
	"time"

	db "barbershop-app/backend/db/generated"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

type appointmentSchemaFixture struct {
	tenant, client, service, professional uuid.UUID
}

func TestAppointmentSchemaProtectsTenantReferencesAndPreservesSnapshots(t *testing.T) {
	resetDatabase(t)
	ctx := context.Background()
	fixture := createAppointmentSchemaFixture(t, ctx, integrationPool)
	other := createAppointmentSchemaFixture(t, ctx, integrationPool)
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	end := start.Add(30 * time.Minute)
	queries := db.New(integrationPool)
	for _, test := range []struct {
		name                          string
		client, service, professional uuid.UUID
	}{
		{"foreign client", other.client, fixture.service, fixture.professional},
		{"foreign service", fixture.client, other.service, fixture.professional},
		{"foreign professional", fixture.client, fixture.service, other.professional},
	} {
		t.Run(test.name, func(t *testing.T) {
			foreign := appointmentSchemaFixture{tenant: fixture.tenant, client: test.client, service: test.service, professional: test.professional}
			_, err := foreign.insert(ctx, queries, start)
			assertAppointmentDatabaseError(t, err, "23503")
		})
	}
	id, err := fixture.insert(ctx, queries, start)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := integrationPool.Exec(ctx, `UPDATE services SET active = false, price_cents = 5000, duration_minutes = 45 WHERE id = $1`, fixture.service); err != nil {
		t.Fatal(err)
	}
	if _, err := integrationPool.Exec(ctx, `UPDATE users SET active = false WHERE id = $1`, fixture.professional); err != nil {
		t.Fatal(err)
	}
	var price, duration int
	var state string
	var startsAt, endsAt, createdAt time.Time
	err = integrationPool.QueryRow(ctx, `SELECT price_cents, duration_minutes, state, starts_at, ends_at, created_at FROM appointments WHERE id = $1`, id).Scan(&price, &duration, &state, &startsAt, &endsAt, &createdAt)
	if err != nil {
		t.Fatal(err)
	}
	if uuid.UUID(id.Bytes).Version() != 4 || price != 1250 || duration != 30 || state != "scheduled" || !start.Equal(startsAt) || !end.Equal(endsAt) || createdAt.IsZero() {
		t.Fatal("appointment did not preserve the recorded price, duration, times and initial state")
	}
}

func TestAppointmentSchemaSerializesOccupationAndAllowsAdjacentBookings(t *testing.T) {
	resetDatabase(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	fixture := createAppointmentSchemaFixture(t, ctx, integrationPool)
	otherProfessional := createAppointmentSchemaProfessional(t, ctx, integrationPool, fixture.tenant)
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	end := start.Add(30 * time.Minute)
	overlap := start.Add(15 * time.Minute)
	first, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Rollback(context.Background())
	firstID, err := fixture.insert(ctx, db.New(first), start)
	if err != nil {
		t.Fatal(err)
	}
	second := make(chan error, 1)
	queries := db.New(integrationPool)
	go func() {
		_, err := fixture.insert(ctx, queries, overlap)
		second <- err
	}()
	waitForBlockedDatabaseQuery(t, ctx, "InsertAppointment")
	if err := first.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-second:
		assertAppointmentDatabaseError(t, err, "23P01")
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	other := fixture
	other.professional = otherProfessional
	if _, err := other.insert(ctx, queries, start); err != nil {
		t.Fatalf("same client with another professional: %v", err)
	}
	if _, err := fixture.insert(ctx, queries, end); err != nil {
		t.Fatalf("adjacent appointment: %v", err)
	}
	if _, err := integrationPool.Exec(ctx, `UPDATE appointments SET state = 'canceled' WHERE id = $1`, firstID); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.insert(ctx, queries, start); err != nil {
		t.Fatalf("canceled appointment did not release occupancy: %v", err)
	}
}

func (fixture appointmentSchemaFixture) insert(ctx context.Context, queries *db.Queries, start time.Time) (pgtype.UUID, error) {
	row, err := queries.InsertAppointment(ctx, db.InsertAppointmentParams{
		EstablishmentID: pgtype.UUID{Bytes: fixture.tenant, Valid: true},
		ClientID:        pgtype.UUID{Bytes: fixture.client, Valid: true},
		ServiceID:       pgtype.UUID{Bytes: fixture.service, Valid: true},
		ProfessionalID:  pgtype.UUID{Bytes: fixture.professional, Valid: true},
		StartsAt:        pgtype.Timestamptz{Time: start, Valid: true},
		EndsAt:          pgtype.Timestamptz{Time: start.Add(30 * time.Minute), Valid: true},
		PriceCents:      1250,
		DurationMinutes: 30,
	})
	return row.ID, err
}

func createAppointmentSchemaFixture(t *testing.T, ctx context.Context, database db.DBTX) appointmentSchemaFixture {
	t.Helper()
	fixture := appointmentSchemaFixture{tenant: uuid.New(), client: uuid.New(), service: uuid.New()}
	if _, err := database.Exec(ctx, `INSERT INTO establishments (id, name, slug, time_zone) VALUES ($1, 'Loja de teste', $2, 'America/Sao_Paulo')`, fixture.tenant, fixture.tenant.String()); err != nil {
		t.Fatal(err)
	}
	fixture.professional = createAppointmentSchemaProfessional(t, ctx, database, fixture.tenant)
	if _, err := database.Exec(ctx, `INSERT INTO clients (id, establishment_id, name, normalized_phone) VALUES ($1, $2, 'Cliente fictício', '+551100000000')`, fixture.client, fixture.tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(ctx, `INSERT INTO services (id, establishment_id, name, price_cents, duration_minutes) VALUES ($1, $2, 'Corte', 1250, 30)`, fixture.service, fixture.tenant); err != nil {
		t.Fatal(err)
	}
	return fixture
}

func createAppointmentSchemaProfessional(t *testing.T, ctx context.Context, database db.DBTX, tenant uuid.UUID) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := database.Exec(ctx, `INSERT INTO users (id, establishment_id, email, normalized_email, role) VALUES ($1, $2, $3, $3, 'professional')`, id, tenant, id.String()+"@example.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(ctx, `INSERT INTO professionals (user_id, establishment_id, name) VALUES ($1, $2, 'Profissional fictício')`, id, tenant); err != nil {
		t.Fatal(err)
	}
	return id
}

func assertAppointmentDatabaseError(t *testing.T, err error, code string) {
	t.Helper()
	var postgresError *pgconn.PgError
	if !errors.As(err, &postgresError) || postgresError.Code != code {
		t.Fatalf("expected SQLSTATE %s, got %v", code, err)
	}
}
