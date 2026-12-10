//go:build integration

package integration_test

import (
	"crypto/sha256"
	"strings"
	"testing"
	"time"

	db "barbershop-app/backend/db/generated"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pressly/goose/v3"
)

func TestAppointmentReschedulingMigrationPreservesHistoryAndTenantReferences(t *testing.T) {
	ctx := t.Context()
	pool, database, directory := newMigrationTestDatabase(t, ctx)
	const previousVersion = 23
	if err := goose.UpToContext(ctx, database, directory, previousVersion); err != nil {
		t.Fatal(err)
	}
	fixture := createAppointmentSchemaFixture(t, ctx, pool)
	other := createAppointmentSchemaFixture(t, ctx, pool)
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	queries := db.New(pool)
	appointment, err := fixture.insert(ctx, queries, start)
	if err != nil {
		t.Fatal(err)
	}
	canceled, err := fixture.insert(ctx, queries, start.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := queries.CancelPublicAppointment(ctx, db.CancelPublicAppointmentParams{
		EstablishmentID: pgtype.UUID{Bytes: fixture.tenant, Valid: true}, AppointmentID: canceled,
		ChangedAt: pgtype.Timestamptz{Time: start, Valid: true},
	}); err != nil {
		t.Fatal(err)
	}
	if err := goose.UpToContext(ctx, database, directory, previousVersion+1); err != nil {
		t.Fatal(err)
	}
	var version int64
	var startsAt time.Time
	var price, duration int32
	if err := pool.QueryRow(ctx, `SELECT schedule_version, starts_at, price_cents, duration_minutes FROM appointments WHERE id = $1`, appointment).
		Scan(&version, &startsAt, &price, &duration); err != nil {
		t.Fatal(err)
	}
	if version != 0 || !startsAt.Equal(start) || price != 1250 || duration != 30 {
		t.Fatal("migration changed an existing booking")
	}
	var historyCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM appointment_state_changes
		WHERE establishment_id = $1 AND appointment_id = $2 AND client_id = $3 AND new_state = 'canceled'`,
		fixture.tenant, canceled, fixture.client).Scan(&historyCount); err != nil || historyCount != 1 {
		t.Fatalf("migration did not preserve cancellation history: count=%d err=%v", historyCount, err)
	}
	const insertRevision = `INSERT INTO appointment_reschedule_revisions
		(establishment_id, appointment_id, client_id, changed_at, operation_key, request_digest, previous_version, new_version,
		 previous_starts_at, previous_ends_at, previous_service_id, previous_professional_id, previous_price_cents, previous_duration_minutes,
		 new_starts_at, new_ends_at, new_service_id, new_professional_id, new_price_cents, new_duration_minutes)
		VALUES ($1, $2, $3, $4, $5, $6, 0, 1, $4, $7, $8, $9, 1250, 30, $7, $10, $11, $9, 1250, 30)`
	key := uuid.New()
	digest := sha256.Sum256([]byte("test fixture"))
	writeRevision := func(id pgtype.UUID, client, service uuid.UUID) error {
		_, err := pool.Exec(ctx, insertRevision, fixture.tenant, id, client, start, key, digest[:],
			start.Add(30*time.Minute), fixture.service, fixture.professional, start.Add(time.Hour), service)
		return err
	}
	assertAppointmentDatabaseError(t, writeRevision(appointment, other.client, fixture.service), "23503")
	otherClientInTenant := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO clients (id, establishment_id, name, normalized_phone)
		VALUES ($1, $2, 'Outro cliente fictício', '+551100000001')`, otherClientInTenant, fixture.tenant); err != nil {
		t.Fatal(err)
	}
	assertAppointmentDatabaseError(t, writeRevision(appointment, otherClientInTenant, fixture.service), "23503")
	assertAppointmentDatabaseError(t, writeRevision(appointment, fixture.client, other.service), "23503")
	if err := writeRevision(appointment, fixture.client, fixture.service); err != nil {
		t.Fatal(err)
	}
	second, err := fixture.insert(ctx, queries, start.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	assertAppointmentDatabaseError(t, writeRevision(second, fixture.client, fixture.service), "23505")
	if err := goose.DownToContext(ctx, database, directory, previousVersion); err == nil || !strings.Contains(err.Error(), "appointment reschedule revisions exist") {
		t.Fatalf("rollback did not protect reschedule history: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM appointment_reschedule_revisions WHERE appointment_id = $1`, appointment).
		Scan(&historyCount); err != nil || historyCount != 1 {
		t.Fatalf("revision did not survive rejected rollback: count=%d err=%v", historyCount, err)
	}

	const staffActorVersion = 26
	if err := goose.UpToContext(ctx, database, directory, staffActorVersion); err != nil {
		t.Fatal(err)
	}
	var changedBy pgtype.UUID
	if err := pool.QueryRow(ctx, "SELECT changed_by FROM appointment_reschedule_revisions WHERE appointment_id = $1", appointment).
		Scan(&changedBy); err != nil || changedBy.Valid {
		t.Fatalf("previous public revision gained a staff actor: actor=%v err=%v", changedBy, err)
	}
	setActor := func(id uuid.UUID) error {
		_, err := pool.Exec(ctx, "UPDATE appointment_reschedule_revisions SET changed_by = $2 WHERE appointment_id = $1", appointment, id)
		return err
	}
	assertAppointmentDatabaseError(t, setActor(other.professional), "23503")
	if err := setActor(fixture.professional); err != nil {
		t.Fatal(err)
	}
	if err := goose.DownToContext(ctx, database, directory, staffActorVersion-1); err == nil ||
		!strings.Contains(err.Error(), "staff appointment reschedule revisions exist") {
		t.Fatalf("rollback did not protect the staff actor: %v", err)
	}
	if err := pool.QueryRow(ctx, "SELECT changed_by FROM appointment_reschedule_revisions WHERE appointment_id = $1", appointment).
		Scan(&changedBy); err != nil || !changedBy.Valid || changedBy.Bytes != fixture.professional {
		t.Fatalf("staff actor did not survive rejected rollback: actor=%v err=%v", changedBy, err)
	}
}
