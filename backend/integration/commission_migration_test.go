//go:build integration

package integration_test

import (
	"strings"
	"testing"
	"time"

	db "barbershop-app/backend/db/generated"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pressly/goose/v3"
)

func TestCommissionMigrationPreservesProfessionalOfferings(t *testing.T) {
	ctx := t.Context()
	pool, database, directory := newMigrationTestDatabase(t, ctx)
	const previousVersion = 29
	if err := goose.UpToContext(ctx, database, directory, previousVersion); err != nil {
		t.Fatal(err)
	}
	queries := db.New(pool)
	setAssociation := func(fixture appointmentSchemaFixture, active bool) {
		t.Helper()
		got, err := queries.SetProfessionalOffering(ctx, db.SetProfessionalOfferingParams{
			EstablishmentID: pgtype.UUID{Bytes: fixture.tenant, Valid: true},
			ProfessionalID:  pgtype.UUID{Bytes: fixture.professional, Valid: true},
			ServiceID:       pgtype.UUID{Bytes: fixture.service, Valid: true},
			Associated:      active,
		})
		if err != nil || got != active {
			t.Fatalf("set association to %v: state=%v err=%v", active, got, err)
		}
	}

	existing := createAppointmentSchemaFixture(t, ctx, pool)
	setAssociation(existing, true)
	operationalStart := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, "UPDATE establishments SET operational_data_started_at = $1 WHERE id = $2", operationalStart, existing.tenant); err != nil {
		t.Fatal(err)
	}
	var originalID pgtype.UUID
	if err := pool.QueryRow(ctx, "SELECT id FROM professional_services WHERE establishment_id = $1", existing.tenant).Scan(&originalID); err != nil {
		t.Fatal(err)
	}

	if err := goose.UpToContext(ctx, database, directory, previousVersion+1); err != nil {
		t.Fatal(err)
	}
	newFixture := createAppointmentSchemaFixture(t, ctx, pool)
	setAssociation(newFixture, true)
	for _, fixture := range []appointmentSchemaFixture{existing, newFixture} {
		var rate, overrideRate pgtype.Int4
		var amount, overrideAmount pgtype.Int8
		err := pool.QueryRow(ctx, `SELECT p.commission_rate_basis_points, p.commission_amount_cents,
			ps.commission_rate_basis_points, ps.commission_amount_cents
			FROM professionals AS p JOIN professional_services AS ps
			ON (p.user_id, p.establishment_id) = (ps.professional_id, ps.establishment_id)
			WHERE p.user_id = $1 AND ps.service_id = $2`, fixture.professional, fixture.service).
			Scan(&rate, &amount, &overrideRate, &overrideAmount)
		if err != nil || rate != (pgtype.Int4{Valid: true}) || amount.Valid || overrideRate.Valid || overrideAmount.Valid {
			t.Fatalf("commission defaults: rate=%v amount=%v overrideRate=%v overrideAmount=%v err=%v", rate, amount, overrideRate, overrideAmount, err)
		}
	}
	_, err := pool.Exec(ctx, `INSERT INTO professional_services (establishment_id, professional_id, service_id)
		VALUES ($1, $2, $3)`, existing.tenant, existing.professional, newFixture.service)
	assertAppointmentDatabaseError(t, err, "23503")

	if _, err := pool.Exec(ctx, "UPDATE professional_services SET commission_rate_basis_points = 0 WHERE id = $1", originalID); err != nil {
		t.Fatal(err)
	}
	setAssociation(existing, false)
	setAssociation(existing, true)

	var id pgtype.UUID
	var rate pgtype.Int4
	var active bool
	var price, duration int32
	var start time.Time
	err = pool.QueryRow(ctx, `SELECT ps.id, ps.commission_rate_basis_points, ps.active, s.price_cents,
		s.duration_minutes, e.operational_data_started_at FROM professional_services AS ps
		JOIN services AS s ON (s.id, s.establishment_id) = (ps.service_id, ps.establishment_id)
		JOIN establishments AS e ON e.id = ps.establishment_id
		WHERE ps.establishment_id = $1 AND ps.professional_id = $2 AND ps.service_id = $3`,
		existing.tenant, existing.professional, existing.service).Scan(&id, &rate, &active, &price, &duration, &start)
	if err != nil || id != originalID || rate != (pgtype.Int4{Valid: true}) || !active ||
		price != 1250 || duration != 30 || !start.Equal(operationalStart) {
		t.Fatalf("reassociation changed persisted state: id=%v rate=%v active=%v price=%d duration=%d start=%v err=%v", id, rate, active, price, duration, start, err)
	}
	if err := goose.DownToContext(ctx, database, directory, previousVersion); err == nil || !strings.Contains(err.Error(), "commission configurations exist") {
		t.Fatalf("rollback did not protect configured commissions: %v", err)
	}
}
