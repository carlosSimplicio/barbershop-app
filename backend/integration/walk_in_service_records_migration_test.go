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

const insertWalkInOperationFixture = `INSERT INTO walk_in_creation_operations
	(establishment_id, operation_key, service_record_id, request_digest) VALUES ($1, $2, $3, '\x01')`

type walkInFixture struct {
	tenant, professional, service, actor uuid.UUID
	appointment, client                  any
	price, version                       any
	occurredAt, completedAt              time.Time
	registeredAt                         any
	voidedVersion                        any
}

// newWalkInFixture describes a valid walk-in registered one day after it happened.
func newWalkInFixture(fixture appointmentSchemaFixture, occurredAt time.Time) walkInFixture {
	return walkInFixture{
		tenant: fixture.tenant, professional: fixture.professional, service: fixture.service, actor: fixture.professional,
		client: fixture.client, price: 1250, version: 0,
		occurredAt: occurredAt, completedAt: occurredAt, registeredAt: occurredAt.Add(24 * time.Hour),
	}
}

func (row walkInFixture) insert(ctx context.Context, database db.DBTX) (uuid.UUID, error) {
	// A void version needs a void, so that the origin check is the only one left to refuse it.
	var voidedAt, voidedBy, voidReason any
	if row.voidedVersion != nil {
		voidedAt, voidedBy, voidReason = row.occurredAt, row.actor, "Motivo"
	}
	var id uuid.UUID
	err := database.QueryRow(ctx, `INSERT INTO service_records
		(establishment_id, appointment_id, professional_id, service_id, client_id, service_price_cents,
		 charged_amount_cents, payment_method, commission_rate_basis_points, commission_amount_cents,
		 occurred_at, completed_at, completed_by, registered_at, walk_in_version,
		 voided_at, voided_by, void_reason, voided_schedule_version)
		VALUES ($1, $2, $3, $4, $5, $6, 1000, 'pix', 1000, 100, $7, $8, $9, $10, $11, $12, $13, $14, $15) RETURNING id`,
		row.tenant, row.appointment, row.professional, row.service, row.client, row.price,
		row.occurredAt, row.completedAt, row.actor, row.registeredAt, row.version,
		voidedAt, voidedBy, voidReason, row.voidedVersion).Scan(&id)
	return id, err
}

func TestWalkInMigrationPreservesAppointmentRecordsAndProtectsWalkIns(t *testing.T) {
	ctx := t.Context()
	pool, database, directory := newMigrationTestDatabase(t, ctx)
	const previousVersion = 33
	if err := goose.UpToContext(ctx, database, directory, previousVersion); err != nil {
		t.Fatal(err)
	}
	fixture := createAppointmentSchemaFixture(t, ctx, pool)
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	execute := func(query string, arguments ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, arguments...); err != nil {
			t.Fatal(err)
		}
	}
	// This is the insertion used by the previous backend, which must keep working after the migration.
	insertAppointmentRecord := func(startsAt time.Time) (pgtype.UUID, uuid.UUID) {
		t.Helper()
		appointment, err := fixture.insert(ctx, db.New(pool), startsAt)
		if err != nil {
			t.Fatal(err)
		}
		var record uuid.UUID
		if err := pool.QueryRow(ctx, insertServiceRecordFixture+" RETURNING id", fixture.tenant, appointment, fixture.professional,
			fixture.service, 1250, "pix", 1000, nil, 125, startsAt, startsAt, fixture.professional).Scan(&record); err != nil {
			t.Fatal(err)
		}
		return appointment, record
	}
	appointment, voided := insertAppointmentRecord(start)
	execute(insertServiceRecordCorrectionFixture, fixture.tenant, voided, appointment, fixture.professional, start, "Motivo",
		1, 2, 1000, "pix", 100, 1250, "pix", 125)
	execute(voidServiceRecordFixture, voided, start, fixture.professional, "Motivo")
	execute("UPDATE service_records SET voided_schedule_version = 3 WHERE id = $1", voided)

	migrate := func() {
		t.Helper()
		if err := goose.UpToContext(ctx, database, directory, previousVersion+1); err != nil {
			t.Fatal(err)
		}
	}
	assertExistingData := func() {
		t.Helper()
		var records, corrections int
		if err := pool.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM service_records WHERE id = $1 AND appointment_id = $2 AND charged_amount_cents = 1250
				AND voided_at IS NOT NULL AND voided_schedule_version = 3),
			(SELECT count(*) FROM service_record_corrections WHERE service_record_id = $1 AND appointment_id = $2)`, voided, appointment).
			Scan(&records, &corrections); err != nil || records != 1 || corrections != 1 {
			t.Fatalf("existing financial data was not preserved: records=%d corrections=%d err=%v", records, corrections, err)
		}
	}
	assertRollbackRefused := func() {
		t.Helper()
		err := goose.DownToContext(ctx, database, directory, previousVersion)
		if err == nil || !strings.Contains(err.Error(), "walk-in service records exist") {
			t.Fatalf("rollback did not protect walk-ins: %v", err)
		}
	}

	migrate()
	assertExistingData()
	insertAppointmentRecord(start.Add(time.Hour))
	if err := goose.DownToContext(ctx, database, directory, previousVersion); err != nil {
		t.Fatalf("rollback with only appointment records: %v", err)
	}
	assertExistingData()
	_, err := pool.Exec(ctx, insertServiceRecordFixture, fixture.tenant, nil, fixture.professional, fixture.service,
		1250, "pix", 1000, nil, 125, start, start, fixture.professional)
	assertAppointmentDatabaseError(t, err, "23502")
	migrate()
	assertExistingData()

	walkIn, err := newWalkInFixture(fixture, start).insert(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	assertRollbackRefused()
	execute(insertWalkInOperationFixture, fixture.tenant, uuid.New(), walkIn)
	assertRollbackRefused()
	execute("DELETE FROM walk_in_creation_operations")
	execute("DELETE FROM service_records WHERE id = $1", walkIn)
	if err := goose.DownToContext(ctx, database, directory, previousVersion); err != nil {
		t.Fatalf("rollback after removing walk-ins: %v", err)
	}
}

func TestWalkInSchemaRefusesInconsistentData(t *testing.T) {
	resetDatabase(t)
	ctx := t.Context()
	fixture := createAppointmentSchemaFixture(t, ctx, integrationPool)
	foreign := createAppointmentSchemaFixture(t, ctx, integrationPool)
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	appointment, err := fixture.insert(ctx, db.New(integrationPool), start)
	if err != nil {
		t.Fatal(err)
	}
	// The appointment origin must refuse each walk-in column on its own.
	withAppointment := func(row *walkInFixture) {
		row.appointment, row.client, row.price, row.registeredAt, row.version = appointment, nil, nil, nil, nil
	}
	for _, test := range []struct {
		name, code string
		change     func(*walkInFixture)
	}{
		{"foreign client", "23503", func(row *walkInFixture) { row.client = foreign.client }},
		{"foreign professional", "23503", func(row *walkInFixture) { row.professional = foreign.professional }},
		{"foreign service", "23503", func(row *walkInFixture) { row.service = foreign.service }},
		{"foreign actor", "23503", func(row *walkInFixture) { row.actor = foreign.professional }},
		{"missing price", "23514", func(row *walkInFixture) { row.price = nil }},
		{"negative price", "23514", func(row *walkInFixture) { row.price = -1 }},
		{"missing registration", "23514", func(row *walkInFixture) { row.registeredAt = nil }},
		{"missing version", "23514", func(row *walkInFixture) { row.version = nil }},
		{"negative version", "23514", func(row *walkInFixture) { row.version = -1 }},
		{"recognized after the service", "23514", func(row *walkInFixture) { row.completedAt = start.Add(time.Hour) }},
		{"registered before the service", "23514", func(row *walkInFixture) { row.registeredAt = start.Add(-time.Second) }},
		{"void version of an appointment", "23514", func(row *walkInFixture) { row.voidedVersion = 1 }},
		{"appointment with client", "23514", func(row *walkInFixture) { withAppointment(row); row.client = fixture.client }},
		{"appointment with price", "23514", func(row *walkInFixture) { withAppointment(row); row.price = 1250 }},
		{"appointment with registration", "23514", func(row *walkInFixture) { withAppointment(row); row.registeredAt = start }},
		{"appointment with walk-in version", "23514", func(row *walkInFixture) { withAppointment(row); row.version = 0 }},
	} {
		t.Run(test.name, func(t *testing.T) {
			row := newWalkInFixture(fixture, start)
			test.change(&row)
			_, err := row.insert(ctx, integrationPool)
			assertAppointmentDatabaseError(t, err, test.code)
		})
	}

	// Walk-ins do not occupy a slot, so two may share the same professional and instant.
	if _, err := newWalkInFixture(fixture, start).insert(ctx, integrationPool); err != nil {
		t.Fatalf("insert walk-in with client: %v", err)
	}
	anonymous := newWalkInFixture(fixture, start)
	anonymous.client, anonymous.registeredAt = nil, start
	if _, err := anonymous.insert(ctx, integrationPool); err != nil {
		t.Fatalf("insert walk-in without client: %v", err)
	}
	_, err = integrationPool.Exec(ctx, "DELETE FROM clients WHERE id = $1", fixture.client)
	assertAppointmentDatabaseError(t, err, "23001")
}

func TestWalkInCorrectionsAndOperationsStayInTheEstablishment(t *testing.T) {
	resetDatabase(t)
	ctx := t.Context()
	fixture := createAppointmentSchemaFixture(t, ctx, integrationPool)
	foreign := createAppointmentSchemaFixture(t, ctx, integrationPool)
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	insertWalkIn := func() uuid.UUID {
		t.Helper()
		record, err := newWalkInFixture(fixture, start).insert(ctx, integrationPool)
		if err != nil {
			t.Fatal(err)
		}
		return record
	}
	record, other := insertWalkIn(), insertWalkIn()
	correct := func(tenant, actor, record uuid.UUID, version int) error {
		_, err := integrationPool.Exec(ctx, insertServiceRecordCorrectionFixture, tenant, record, nil, actor, start, "Motivo",
			version, version+1, 1000, "pix", 100, 500, "cash", 50)
		return err
	}
	assertAppointmentDatabaseError(t, correct(foreign.tenant, foreign.professional, record, 0), "23503")
	assertAppointmentDatabaseError(t, correct(fixture.tenant, fixture.professional, uuid.New(), 0), "23503")
	if err := correct(fixture.tenant, fixture.professional, record, 0); err != nil {
		t.Fatalf("correct walk-in: %v", err)
	}
	assertAppointmentDatabaseError(t, correct(fixture.tenant, fixture.professional, record, 0), "23505")
	if err := correct(fixture.tenant, fixture.professional, record, 1); err != nil {
		t.Fatalf("correct the next version: %v", err)
	}
	if err := correct(fixture.tenant, fixture.professional, other, 0); err != nil {
		t.Fatalf("correct the same version of another walk-in: %v", err)
	}

	key := uuid.New()
	recordOperation := func(tenant, record uuid.UUID) error {
		_, err := integrationPool.Exec(ctx, insertWalkInOperationFixture, tenant, key, record)
		return err
	}
	assertAppointmentDatabaseError(t, recordOperation(foreign.tenant, record), "23503")
	if err := recordOperation(fixture.tenant, record); err != nil {
		t.Fatal(err)
	}
	assertAppointmentDatabaseError(t, recordOperation(fixture.tenant, other), "23505")
	foreignRecord, err := newWalkInFixture(foreign, start).insert(ctx, integrationPool)
	if err != nil {
		t.Fatal(err)
	}
	if err := recordOperation(foreign.tenant, foreignRecord); err != nil {
		t.Fatalf("another establishment could not use the same key: %v", err)
	}
}
