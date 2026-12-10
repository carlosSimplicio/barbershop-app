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

func TestAppointmentCancellationMigrationPreservesHistoryAndProtectsActors(t *testing.T) {
	ctx := t.Context()
	pool, database, directory := newMigrationTestDatabase(t, ctx)
	const previousVersion = 22
	if err := goose.UpToContext(ctx, database, directory, previousVersion); err != nil {
		t.Fatal(err)
	}
	fixture := createAppointmentSchemaFixture(t, ctx, pool)
	foreign := createAppointmentSchemaFixture(t, ctx, pool)
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	queries := db.New(pool)
	legacy, err := fixture.insert(ctx, queries, start)
	if err != nil {
		t.Fatal(err)
	}
	public, err := fixture.insert(ctx, queries, start.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	block, err := insertCancellationBlock(ctx, pool, fixture, start, start.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO appointment_state_changes
		(establishment_id, appointment_id, block_id, changed_by, changed_at, reason, previous_state, new_state)
		VALUES ($1, $2, $3, $4, $5, 'Ajuste da jornada', 'scheduled', 'canceled')`,
		fixture.tenant, legacy, block, fixture.professional, start)
	if err != nil {
		t.Fatal(err)
	}
	if err := goose.UpToContext(ctx, database, directory, previousVersion+1); err != nil {
		t.Fatal(err)
	}
	var storedBlock, storedActor uuid.UUID
	var storedClient pgtype.UUID
	var reason string
	err = pool.QueryRow(ctx, `SELECT block_id, changed_by, reason, client_id FROM appointment_state_changes
		WHERE appointment_id = $1`, legacy).Scan(&storedBlock, &storedActor, &reason, &storedClient)
	if err != nil || storedBlock != block || storedActor != fixture.professional || reason != "Ajuste da jornada" || storedClient.Valid {
		t.Fatalf("existing block history did not survive migration: %v", err)
	}
	const insertPublicHistory = `INSERT INTO appointment_state_changes
		(establishment_id, appointment_id, client_id, changed_at, previous_state, new_state)
		VALUES ($1, $2, $3, $4, 'scheduled', 'canceled')`
	_, err = pool.Exec(ctx, insertPublicHistory, fixture.tenant, public, foreign.client, start)
	assertAppointmentDatabaseError(t, err, "23503")
	_, err = pool.Exec(ctx, insertPublicHistory, fixture.tenant, public, nil, start)
	assertAppointmentDatabaseError(t, err, "23514")
	_, err = pool.Exec(ctx, `UPDATE appointment_state_changes SET client_id = $1 WHERE appointment_id = $2`, fixture.client, legacy)
	assertAppointmentDatabaseError(t, err, "23514")
	if _, err := pool.Exec(ctx, insertPublicHistory, fixture.tenant, public, fixture.client, start); err != nil {
		t.Fatalf("insert public cancellation history: %v", err)
	}
	if err := goose.DownToContext(ctx, database, directory, previousVersion); err == nil || !strings.Contains(err.Error(), "public cancellation history exists") {
		t.Fatalf("rollback did not protect public cancellation history: %v", err)
	}
	var actor uuid.UUID
	var changedAt time.Time
	err = pool.QueryRow(ctx, `SELECT client_id, changed_at FROM appointment_state_changes WHERE appointment_id = $1
		AND block_id IS NULL AND changed_by IS NULL AND reason IS NULL AND previous_state = 'scheduled' AND new_state = 'canceled'`, public).Scan(&actor, &changedAt)
	if err != nil || actor != fixture.client || !changedAt.Equal(start) {
		t.Fatalf("public history did not survive rejected rollback: %v", err)
	}

	const staffVersion = 27
	if err := goose.UpToContext(ctx, database, directory, staffVersion); err != nil {
		t.Fatal(err)
	}
	var legacyCount int
	err = pool.QueryRow(ctx, `SELECT count(*) FROM appointment_state_changes
		WHERE appointment_id IN ($1, $2) AND previous_schedule_version IS NULL AND new_schedule_version IS NULL`, legacy, public).
		Scan(&legacyCount)
	if err != nil || legacyCount != 2 {
		t.Fatalf("historical block and public records were changed: count=%d err=%v", legacyCount, err)
	}
	staff, err := fixture.insert(ctx, queries, start.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	params := db.ApplyAgendaStateChangeParams{
		EstablishmentID: pgtype.UUID{Bytes: fixture.tenant, Valid: true},
		AppointmentID:   staff, PreviousState: "scheduled", NewState: "canceled",
		PreviousVersion: pgtype.Int8{Int64: 0, Valid: true},
		ChangedAt:       pgtype.Timestamptz{Time: start, Valid: true},
		ChangedBy:       pgtype.UUID{Bytes: foreign.professional, Valid: true},
		Reason:          pgtype.Text{String: "Solicitação confirmada", Valid: true},
	}
	_, err = queries.ApplyAgendaStateChange(ctx, params)
	assertAppointmentDatabaseError(t, err, "23503")
	params.ChangedBy.Bytes = fixture.professional
	written, err := queries.ApplyAgendaStateChange(ctx, params)
	if err != nil || written != 1 {
		t.Fatalf("failed audit prevented a later valid state change: written=%d err=%v", written, err)
	}
	if err := goose.DownToContext(ctx, database, directory, staffVersion-1); err == nil || !strings.Contains(err.Error(), "staff appointment state changes exist") {
		t.Fatalf("rollback did not protect the staff history: %v", err)
	}
}
