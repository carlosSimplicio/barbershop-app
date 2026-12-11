//go:build integration

package integration_test

import (
	"strings"
	"testing"
	"time"

	db "barbershop-app/backend/db/generated"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pressly/goose/v3"
)

const voidServiceRecordFixture = `UPDATE service_records SET voided_at = $2, voided_by = $3, void_reason = $4 WHERE id = $1`

const insertServiceRecordCorrectionFixture = `INSERT INTO service_record_corrections
	(establishment_id, service_record_id, appointment_id, corrected_by, corrected_at, reason,
	 previous_schedule_version, new_schedule_version,
	 previous_charged_amount_cents, previous_payment_method, previous_commission_amount_cents,
	 new_charged_amount_cents, new_payment_method, new_commission_amount_cents)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`

func TestServiceRecordCorrectionsMigrationPreservesAndProtectsFinancialData(t *testing.T) {
	ctx := t.Context()
	pool, database, directory := newMigrationTestDatabase(t, ctx)
	const previousVersion = 31
	if err := goose.UpToContext(ctx, database, directory, previousVersion); err != nil {
		t.Fatal(err)
	}
	fixture := createAppointmentSchemaFixture(t, ctx, pool)
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	appointment, err := fixture.insert(ctx, db.New(pool), start)
	if err != nil {
		t.Fatal(err)
	}
	execute := func(query string, arguments ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, arguments...); err != nil {
			t.Fatal(err)
		}
	}
	insertChange := func(reason any, previous, next string, version int64) error {
		_, err := pool.Exec(ctx, insertStaffStateChangeFixture, fixture.tenant, appointment, fixture.professional, start, reason, previous, next, version)
		return err
	}
	insertRecord := func() error {
		_, err := pool.Exec(ctx, insertServiceRecordFixture, fixture.tenant, appointment, fixture.professional, fixture.service,
			1250, "pix", 1000, nil, 125, start, start, fixture.professional)
		return err
	}
	if err := insertChange(nil, "scheduled", "completed", 0); err != nil {
		t.Fatal(err)
	}
	if err := insertRecord(); err != nil {
		t.Fatal(err)
	}
	assertExistingData := func() {
		t.Helper()
		var records, changes int
		if err := pool.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM service_records WHERE appointment_id = $1 AND charged_amount_cents = 1250 AND payment_method = 'pix'
				AND commission_rate_basis_points = 1000 AND commission_amount_cents = 125),
			(SELECT count(*) FROM appointment_state_changes WHERE appointment_id = $1 AND new_state = 'completed')`, appointment).
			Scan(&records, &changes); err != nil || records != 1 || changes != 1 {
			t.Fatalf("existing completion was not preserved: records=%d changes=%d err=%v", records, changes, err)
		}
	}
	migrate := func() {
		t.Helper()
		if err := goose.UpToContext(ctx, database, directory, previousVersion+1); err != nil {
			t.Fatal(err)
		}
	}
	assertRollbackRefused := func(protected string) {
		t.Helper()
		err := goose.DownToContext(ctx, database, directory, previousVersion)
		if err == nil || !strings.Contains(err.Error(), "service record corrections or voids exist") {
			t.Fatalf("rollback did not protect %s: %v", protected, err)
		}
	}

	migrate()
	assertExistingData()
	var current int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM service_records WHERE voided_at IS NULL AND voided_by IS NULL AND void_reason IS NULL").Scan(&current); err != nil || current != 1 {
		t.Fatalf("existing record did not stay valid: count=%d err=%v", current, err)
	}
	if err := goose.DownToContext(ctx, database, directory, previousVersion); err != nil {
		t.Fatalf("rollback with only an ordinary completion: %v", err)
	}
	assertExistingData()
	assertAppointmentDatabaseError(t, insertRecord(), "23505")
	assertAppointmentDatabaseError(t, insertChange("Motivo", "completed", "canceled", 1), "23514")
	migrate()

	for _, change := range []struct{ previous, next string }{
		{"completed", "canceled"}, {"completed", "no_show"}, {"canceled", "completed"}, {"no_show", "completed"},
	} {
		assertAppointmentDatabaseError(t, insertChange(nil, change.previous, change.next, 1), "23514")
		if err := insertChange("Motivo", change.previous, change.next, 1); err != nil {
			t.Fatalf("%s to %s: %v", change.previous, change.next, err)
		}
		assertRollbackRefused(change.previous + " to " + change.next)
		execute("DELETE FROM appointment_state_changes WHERE previous_schedule_version = 1")
	}
	for _, change := range []struct {
		reason         any
		previous, next string
	}{
		{"Motivo", "completed", "scheduled"},
		{"Motivo", "completed", "completed"},
		{"Motivo", "scheduled", "completed"},
		{nil, "scheduled", "canceled"},
	} {
		assertAppointmentDatabaseError(t, insertChange(change.reason, change.previous, change.next, 1), "23514")
	}
	if err := insertChange(nil, "scheduled", "no_show", 1); err != nil {
		t.Fatalf("no-show stopped being accepted: %v", err)
	}

	var record uuid.UUID
	if err := pool.QueryRow(ctx, "SELECT id FROM service_records WHERE appointment_id = $1", appointment).Scan(&record); err != nil {
		t.Fatal(err)
	}
	execute(insertServiceRecordCorrectionFixture, fixture.tenant, record, appointment, fixture.professional, start, "Motivo",
		1, 2, 1250, "pix", 125, 1000, "pix", 100)
	assertRollbackRefused("a correction")
	execute("DELETE FROM service_record_corrections")
	execute(voidServiceRecordFixture, record, start, fixture.professional, "Motivo")
	assertRollbackRefused("a voided record")
}

func TestServiceRecordVoidSchemaKeepsOneCurrentRecord(t *testing.T) {
	resetDatabase(t)
	ctx := t.Context()
	fixture := createAppointmentSchemaFixture(t, ctx, integrationPool)
	foreign := createAppointmentSchemaFixture(t, ctx, integrationPool)
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	appointment, err := fixture.insert(ctx, db.New(integrationPool), start)
	if err != nil {
		t.Fatal(err)
	}
	insert := func() (uuid.UUID, error) {
		var id uuid.UUID
		err := integrationPool.QueryRow(ctx, insertServiceRecordFixture+" RETURNING id", fixture.tenant, appointment, fixture.professional,
			fixture.service, 1250, "pix", 1000, nil, 125, start, start, fixture.professional).Scan(&id)
		return id, err
	}
	void := func(record uuid.UUID, at, actor, reason any) error {
		_, err := integrationPool.Exec(ctx, voidServiceRecordFixture, record, at, actor, reason)
		return err
	}
	record, err := insert()
	if err != nil {
		t.Fatal(err)
	}
	assertAppointmentDatabaseError(t, void(record, nil, fixture.professional, "Motivo"), "23514")
	assertAppointmentDatabaseError(t, void(record, start, nil, "Motivo"), "23514")
	assertAppointmentDatabaseError(t, void(record, start, fixture.professional, nil), "23514")
	assertAppointmentDatabaseError(t, void(record, start, foreign.professional, "Motivo"), "23503")

	// Two voided records prove that repeated corrections never collide with the audit trail.
	for range 2 {
		_, err := insert()
		assertAppointmentDatabaseError(t, err, "23505")
		if err := void(record, start, fixture.professional, "Motivo"); err != nil {
			t.Fatalf("void current record: %v", err)
		}
		if record, err = insert(); err != nil {
			t.Fatalf("insert record after void: %v", err)
		}
	}
}

func TestServiceRecordVoidVersionMigrationPreservesLegacyVoids(t *testing.T) {
	ctx := t.Context()
	pool, database, directory := newMigrationTestDatabase(t, ctx)
	const legacyVersion = 32
	if err := goose.UpToContext(ctx, database, directory, legacyVersion); err != nil {
		t.Fatal(err)
	}
	fixture := createAppointmentSchemaFixture(t, ctx, pool)
	at := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	appointment, err := fixture.insert(ctx, db.New(pool), at)
	if err != nil {
		t.Fatal(err)
	}
	insert := func() uuid.UUID {
		t.Helper()
		var record uuid.UUID
		err := pool.QueryRow(ctx, insertServiceRecordFixture+" RETURNING id", fixture.tenant, appointment,
			fixture.professional, fixture.service, 1250, "pix", 1000, nil, 125, at, at, fixture.professional).Scan(&record)
		if err != nil {
			t.Fatal(err)
		}
		return record
	}
	legacy := insert()
	if _, err := pool.Exec(ctx, voidServiceRecordFixture, legacy, at, fixture.professional, "Motivo legado"); err != nil {
		t.Fatal(err)
	}
	migrate := func() {
		t.Helper()
		if err := goose.UpToContext(ctx, database, directory, legacyVersion+1); err != nil {
			t.Fatal(err)
		}
		var version pgtype.Int8
		var reason string
		err := pool.QueryRow(ctx, "SELECT voided_schedule_version, void_reason FROM service_records WHERE id = $1", legacy).Scan(&version, &reason)
		if err != nil || version.Valid || reason != "Motivo legado" {
			t.Fatalf("legacy void changed: version=%v reason=%q err=%v", version, reason, err)
		}
	}
	migrate()
	if err := goose.DownToContext(ctx, database, directory, legacyVersion); err != nil {
		t.Fatalf("rollback with only legacy voids: %v", err)
	}
	migrate()

	setVersion := func(record uuid.UUID, version int64) error {
		_, err := pool.Exec(ctx, "UPDATE service_records SET voided_schedule_version = $2 WHERE id = $1", record, version)
		return err
	}
	current := insert()
	assertAppointmentDatabaseError(t, setVersion(current, 2), "23514")
	assertAppointmentDatabaseError(t, setVersion(legacy, 0), "23514")
	if err := setVersion(legacy, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, voidServiceRecordFixture, current, at, fixture.professional, "Outro motivo"); err != nil {
		t.Fatal(err)
	}
	assertAppointmentDatabaseError(t, setVersion(current, 2), "23505")
	if err := goose.DownToContext(ctx, database, directory, legacyVersion); err == nil || !strings.Contains(err.Error(), "service record void versions exist") {
		t.Fatalf("rollback did not protect the recorded void version: %v", err)
	}
}

func TestServiceRecordCorrectionSchemaRefusesInconsistentData(t *testing.T) {
	resetDatabase(t)
	ctx := t.Context()
	fixture := createAppointmentSchemaFixture(t, ctx, integrationPool)
	foreign := createAppointmentSchemaFixture(t, ctx, integrationPool)
	queries := db.New(integrationPool)
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	appointment, err := fixture.insert(ctx, queries, start)
	if err != nil {
		t.Fatal(err)
	}
	other, err := fixture.insert(ctx, queries, start.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var record uuid.UUID
	if err := integrationPool.QueryRow(ctx, insertServiceRecordFixture+" RETURNING id", fixture.tenant, appointment, fixture.professional,
		fixture.service, 1250, "pix", 1000, nil, 125, start, start, fixture.professional).Scan(&record); err != nil {
		t.Fatal(err)
	}
	type terms struct {
		charged    int
		payment    any
		commission int
	}
	type correction struct {
		tenant, actor     uuid.UUID
		appointment       pgtype.UUID
		reason            any
		previous, next    int64
		original, updated terms
	}
	valid := func() correction {
		return correction{fixture.tenant, fixture.professional, appointment, "Motivo", 1, 2, terms{1250, "pix", 125}, terms{1000, "cash", 100}}
	}
	insert := func(row correction) error {
		_, err := integrationPool.Exec(ctx, insertServiceRecordCorrectionFixture, row.tenant, record, row.appointment, row.actor, start, row.reason,
			row.previous, row.next, row.original.charged, row.original.payment, row.original.commission,
			row.updated.charged, row.updated.payment, row.updated.commission)
		return err
	}
	for _, test := range []struct {
		name, code string
		change     func(*correction)
	}{
		{"foreign establishment", "23503", func(row *correction) { row.tenant, row.actor = foreign.tenant, foreign.professional }},
		{"foreign actor", "23503", func(row *correction) { row.actor = foreign.professional }},
		{"record of another appointment", "23503", func(row *correction) { row.appointment = other }},
		{"missing reason", "23502", func(row *correction) { row.reason = nil }},
		{"negative version", "23514", func(row *correction) { row.previous, row.next = -1, 0 }},
		{"skipped version", "23514", func(row *correction) { row.next = 3 }},
		{"unknown previous payment", "23514", func(row *correction) { row.original.payment = "check" }},
		{"unknown new payment", "23514", func(row *correction) { row.updated.payment = "check" }},
		{"charged without new payment", "23514", func(row *correction) { row.updated.payment = nil }},
		{"charged without previous payment", "23514", func(row *correction) { row.original.payment = nil }},
		{"free with payment", "23514", func(row *correction) { row.updated = terms{0, "pix", 0} }},
		{"negative charge", "23514", func(row *correction) { row.updated = terms{-1, "pix", 0} }},
		{"previous commission above charge", "23514", func(row *correction) { row.original.commission = 1251 }},
		{"new commission above charge", "23514", func(row *correction) { row.updated.commission = 1001 }},
		{"negative commission", "23514", func(row *correction) { row.updated.commission = -1 }},
	} {
		t.Run(test.name, func(t *testing.T) {
			row := valid()
			test.change(&row)
			assertAppointmentDatabaseError(t, insert(row), test.code)
		})
	}
	if err := insert(valid()); err != nil {
		t.Fatalf("insert valid correction: %v", err)
	}
	assertAppointmentDatabaseError(t, insert(valid()), "23505")
	free := valid()
	free.previous, free.next, free.original, free.updated = 2, 3, free.updated, terms{0, nil, 0}
	if err := insert(free); err != nil {
		t.Fatalf("insert correction to free: %v", err)
	}
	_, err = integrationPool.Exec(ctx, "DELETE FROM service_records WHERE id = $1", record)
	assertAppointmentDatabaseError(t, err, "23001")
}
