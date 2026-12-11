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

const insertServiceRecordFixture = `INSERT INTO service_records
	(establishment_id, appointment_id, professional_id, service_id, charged_amount_cents, payment_method,
	 commission_rate_basis_points, commission_rule_amount_cents, commission_amount_cents, occurred_at, completed_at, completed_by)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`

const insertStaffStateChangeFixture = `INSERT INTO appointment_state_changes
	(establishment_id, appointment_id, changed_by, changed_at, reason, previous_state, new_state,
	 previous_schedule_version, new_schedule_version)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8::bigint, $8::bigint + 1)`

func TestServiceRecordsMigrationPreservesHistoryAndProtectsFinancialData(t *testing.T) {
	ctx := t.Context()
	pool, database, directory := newMigrationTestDatabase(t, ctx)
	const previousVersion = 30
	if err := goose.UpToContext(ctx, database, directory, previousVersion); err != nil {
		t.Fatal(err)
	}
	fixture := createAppointmentSchemaFixture(t, ctx, pool)
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	appointment, err := fixture.insert(ctx, db.New(pool), start)
	if err != nil {
		t.Fatal(err)
	}
	insertChange := func(reason any, previous, next string, version int64) error {
		_, err := pool.Exec(ctx, insertStaffStateChangeFixture, fixture.tenant, appointment, fixture.professional, start, reason, previous, next, version)
		return err
	}
	for _, change := range []struct {
		reason         any
		previous, next string
	}{
		{nil, "scheduled", "no_show"},
		{"Estado conferido", "no_show", "canceled"},
		{"Estado conferido", "canceled", "scheduled"},
	} {
		version := map[string]int64{"scheduled": 0, "no_show": 1, "canceled": 2}[change.previous]
		if err := insertChange(change.reason, change.previous, change.next, version); err != nil {
			t.Fatal(err)
		}
	}
	assertAppointmentDatabaseError(t, insertChange(nil, "scheduled", "completed", 3), "23514")

	migrate := func() {
		t.Helper()
		if err := goose.UpToContext(ctx, database, directory, previousVersion+1); err != nil {
			t.Fatal(err)
		}
	}
	migrate()
	if err := goose.DownToContext(ctx, database, directory, previousVersion); err != nil {
		t.Fatalf("rollback without financial data: %v", err)
	}
	assertAppointmentDatabaseError(t, insertChange(nil, "scheduled", "completed", 3), "23514")
	migrate()
	var preserved int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM appointment_state_changes WHERE appointment_id = $1", appointment).Scan(&preserved); err != nil || preserved != 3 {
		t.Fatalf("existing history was not preserved: count=%d err=%v", preserved, err)
	}

	for _, refused := range []struct {
		name           string
		reason         any
		previous, next string
	}{
		{"completion with reason", "Motivo", "scheduled", "completed"},
		{"canceled to completed", nil, "canceled", "completed"},
		{"justified canceled to completed", "Motivo", "canceled", "completed"},
		{"no-show to completed", "Motivo", "no_show", "completed"},
		{"completed to scheduled", "Motivo", "completed", "scheduled"},
		{"completed to canceled", "Motivo", "completed", "canceled"},
		{"cancellation without reason", nil, "scheduled", "canceled"},
		{"unchanged state", "Motivo", "scheduled", "scheduled"},
	} {
		t.Run(refused.name, func(t *testing.T) {
			assertAppointmentDatabaseError(t, insertChange(refused.reason, refused.previous, refused.next, 3), "23514")
		})
	}
	_, err = pool.Exec(ctx, `INSERT INTO appointment_state_changes
		(establishment_id, appointment_id, client_id, changed_at, previous_state, new_state, public_schedule_version)
		VALUES ($1, $2, $3, $4, 'scheduled', 'completed', 3)`, fixture.tenant, appointment, fixture.client, start)
	assertAppointmentDatabaseError(t, err, "23514")
	block, err := insertCancellationBlock(ctx, pool, fixture, start, start.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	insertBlockChange := func(previous, next string) error {
		_, err := pool.Exec(ctx, `INSERT INTO appointment_state_changes
			(establishment_id, appointment_id, block_id, changed_by, changed_at, reason, previous_state, new_state)
			VALUES ($1, $2, $3, $4, $5, 'Ajuste da jornada', $6, $7)`,
			fixture.tenant, appointment, block, fixture.professional, start, previous, next)
		return err
	}
	assertAppointmentDatabaseError(t, insertBlockChange("scheduled", "completed"), "23514")
	assertAppointmentDatabaseError(t, insertBlockChange("completed", "canceled"), "23514")
	if err := insertBlockChange("scheduled", "canceled"); err != nil {
		t.Fatalf("block cancellation stopped being accepted: %v", err)
	}

	if err := insertChange(nil, "scheduled", "completed", 3); err != nil {
		t.Fatalf("record completion in history: %v", err)
	}
	if err := goose.DownToContext(ctx, database, directory, previousVersion); err == nil || !strings.Contains(err.Error(), "service records or completed appointments exist") {
		t.Fatalf("rollback did not protect completion history: %v", err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM appointment_state_changes WHERE new_state = 'completed'"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, insertServiceRecordFixture, fixture.tenant, appointment, fixture.professional, fixture.service,
		1250, "pix", 1000, nil, 125, start, start, fixture.professional); err != nil {
		t.Fatal(err)
	}
	if err := goose.DownToContext(ctx, database, directory, previousVersion); err == nil || !strings.Contains(err.Error(), "service records or completed appointments exist") {
		t.Fatalf("rollback did not protect financial records: %v", err)
	}
}

func TestServiceRecordSchemaRefusesInconsistentFinancialData(t *testing.T) {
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
	foreignAppointment, err := foreign.insert(ctx, queries, start)
	if err != nil {
		t.Fatal(err)
	}
	type record struct {
		appointment                  pgtype.UUID
		professional, service, actor uuid.UUID
		charged                      int
		payment, rate, ruleAmount    any
		commission                   int
	}
	valid := func() record {
		return record{appointment, fixture.professional, fixture.service, fixture.professional, 1250, "card", nil, 300, 300}
	}
	insert := func(row record) error {
		_, err := integrationPool.Exec(ctx, insertServiceRecordFixture, fixture.tenant, row.appointment, row.professional, row.service,
			row.charged, row.payment, row.rate, row.ruleAmount, row.commission, start, start.Add(time.Hour), row.actor)
		return err
	}
	for _, test := range []struct {
		name, code string
		change     func(*record)
	}{
		{"foreign appointment", "23503", func(row *record) { row.appointment = foreignAppointment }},
		{"foreign professional", "23503", func(row *record) { row.professional = foreign.professional }},
		{"foreign service", "23503", func(row *record) { row.service = foreign.service }},
		{"foreign actor", "23503", func(row *record) { row.actor = foreign.professional }},
		{"unknown payment method", "23514", func(row *record) { row.payment = "check" }},
		{"charged without payment method", "23514", func(row *record) { row.payment = nil }},
		{"free with payment method", "23514", func(row *record) { row.charged, row.commission = 0, 0 }},
		{"negative charge", "23514", func(row *record) { row.charged, row.commission = -1, 0 }},
		{"missing commission rule", "23514", func(row *record) { row.ruleAmount = nil }},
		{"two commission rules", "23514", func(row *record) { row.rate = 1000 }},
		{"commission above charge", "23514", func(row *record) { row.commission = 1251 }},
		{"negative commission", "23514", func(row *record) { row.commission = -1 }},
	} {
		t.Run(test.name, func(t *testing.T) {
			row := valid()
			test.change(&row)
			assertAppointmentDatabaseError(t, insert(row), test.code)
		})
	}
	if err := insert(valid()); err != nil {
		t.Fatalf("insert valid service record: %v", err)
	}
	assertAppointmentDatabaseError(t, insert(valid()), "23505")
	_, err = integrationPool.Exec(ctx, "DELETE FROM appointments WHERE id = $1", appointment)
	assertAppointmentDatabaseError(t, err, "23001")

	free, err := fixture.insert(ctx, queries, start.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	row := valid()
	row.appointment, row.charged, row.payment, row.commission = free, 0, nil, 0
	if err := insert(row); err != nil {
		t.Fatalf("insert free service record: %v", err)
	}
}

func TestServiceRecordInsertionCopiesOnlyCompletedAppointments(t *testing.T) {
	resetDatabase(t)
	ctx := t.Context()
	fixture := createAppointmentSchemaFixture(t, ctx, integrationPool)
	actor := createAppointmentSchemaProfessional(t, ctx, integrationPool, fixture.tenant)
	queries := db.New(integrationPool)
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	appointment, err := fixture.insert(ctx, queries, start)
	if err != nil {
		t.Fatal(err)
	}
	params := db.InsertAppointmentServiceRecordParams{
		EstablishmentID: pgtype.UUID{Bytes: fixture.tenant, Valid: true}, AppointmentID: appointment,
		ChargedAmountCents: 1250, PaymentMethod: pgtype.Text{String: "cash", Valid: true},
		CommissionRateBasisPoints: pgtype.Int4{Int32: 1000, Valid: true}, CommissionAmountCents: 125,
		CompletedAt: pgtype.Timestamptz{Time: start.Add(time.Hour), Valid: true},
		CompletedBy: pgtype.UUID{Bytes: actor, Valid: true},
	}
	if written, err := queries.InsertAppointmentServiceRecord(ctx, params); err != nil || written != 0 {
		t.Fatalf("scheduled appointment produced a financial record: written=%d err=%v", written, err)
	}
	if _, err := integrationPool.Exec(ctx, "UPDATE appointments SET state = 'completed' WHERE id = $1", appointment); err != nil {
		t.Fatal(err)
	}
	if written, err := queries.InsertAppointmentServiceRecord(ctx, params); err != nil || written != 1 {
		t.Fatalf("completed appointment did not produce a record: written=%d err=%v", written, err)
	}
	if _, err := integrationPool.Exec(ctx, "UPDATE services SET price_cents = 9000 WHERE id = $1", fixture.service); err != nil {
		t.Fatal(err)
	}
	var professional, service, completedBy uuid.UUID
	var charged, rate, commission int
	var payment string
	var ruleAmount pgtype.Int8
	var occurred, completed time.Time
	err = integrationPool.QueryRow(ctx, `SELECT professional_id, service_id, charged_amount_cents, payment_method, commission_rate_basis_points,
		commission_rule_amount_cents, commission_amount_cents, occurred_at, completed_at, completed_by
		FROM service_records WHERE appointment_id = $1`, appointment).
		Scan(&professional, &service, &charged, &payment, &rate, &ruleAmount, &commission, &occurred, &completed, &completedBy)
	if err != nil || professional != fixture.professional || service != fixture.service || charged != 1250 ||
		payment != "cash" || rate != 1000 || ruleAmount.Valid || commission != 125 || completedBy != actor ||
		!occurred.Equal(start) || !completed.Equal(start.Add(time.Hour)) {
		t.Fatalf("unexpected record: professional=%s service=%s charged=%d payment=%s rate=%d rule_amount=%v commission=%d occurred=%s completed=%s actor=%s err=%v",
			professional, service, charged, payment, rate, ruleAmount, commission, occurred, completed, completedBy, err)
	}
}
