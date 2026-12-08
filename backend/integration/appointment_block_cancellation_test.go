//go:build integration

package integration_test

import (
	"context"
	"testing"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/appointments"
	"barbershop-app/backend/internal/auth"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestAppointmentCancellationKeepsAuditHistory(t *testing.T) {
	resetDatabase(t)
	ctx := context.Background()
	fixture := createAppointmentSchemaFixture(t, ctx, integrationPool)
	other := createAppointmentSchemaFixture(t, ctx, integrationPool)
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	queries := db.New(integrationPool)
	id, err := fixture.insert(ctx, queries, start)
	if err != nil {
		t.Fatal(err)
	}
	foreignID, err := other.insert(ctx, queries, start)
	if err != nil {
		t.Fatal(err)
	}
	adjacentID, err := fixture.insert(ctx, queries, start.Add(45*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	principal := auth.Principal{Role: "professional", EstablishmentID: fixture.tenant.String(), UserID: fixture.professional.String()}
	changedAt := start.Add(20 * time.Minute)
	var block uuid.UUID
	err = pgx.BeginFunc(ctx, integrationPool, func(tx pgx.Tx) error {
		block, err = insertCancellationBlock(ctx, tx, fixture, start.Add(15*time.Minute), start.Add(45*time.Minute))
		if err != nil {
			return err
		}
		input := appointments.BlockCancellation{ProfessionalID: fixture.professional, BlockID: block,
			AppointmentIDs: []uuid.UUID{id.Bytes, foreignID.Bytes, adjacentID.Bytes}, Reason: "  Ajuste da jornada  ", ChangedAt: changedAt}
		for _, want := range []int64{1, 0} {
			count, err := appointments.CancelForBlock(ctx, db.New(tx), principal, input)
			if err != nil {
				return err
			}
			if count != want {
				t.Fatalf("transition count = %d, want %d", count, want)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var actor, auditBlock, client uuid.UUID
	var state, reason, previous, next string
	var at, startsAt, endsAt time.Time
	var price, duration int32
	err = integrationPool.QueryRow(ctx, `SELECT a.state, a.client_id, a.starts_at, a.ends_at, a.price_cents, a.duration_minutes,
		h.block_id, h.changed_by, h.changed_at, h.reason, h.previous_state, h.new_state
		FROM appointments a JOIN appointment_state_changes h ON h.appointment_id=a.id AND h.establishment_id=a.establishment_id WHERE a.id=$1`, id).
		Scan(&state, &client, &startsAt, &endsAt, &price, &duration, &auditBlock, &actor, &at, &reason, &previous, &next)
	if err != nil || state != "canceled" || client != fixture.client || !startsAt.Equal(start) || !endsAt.Equal(start.Add(30*time.Minute)) || price != 1250 || duration != 30 ||
		auditBlock != block || actor != fixture.professional || !at.Equal(changedAt) || reason != "Ajuste da jornada" || previous != "scheduled" || next != "canceled" {
		t.Fatalf("cancellation lost appointment data or audit metadata: %v", err)
	}
	for _, unaffected := range []any{foreignID, adjacentID} {
		if err := integrationPool.QueryRow(ctx, `SELECT state FROM appointments WHERE id=$1`, unaffected).Scan(&state); err != nil || state != "scheduled" {
			t.Fatalf("an out-of-scope booking was canceled: %v", err)
		}
	}
	var count int
	if err := integrationPool.QueryRow(ctx, `SELECT count(*) FROM appointment_state_changes WHERE appointment_id=$1`, id).Scan(&count); err != nil || count != 1 {
		t.Fatalf("expected one audit after repetition, got %d: %v", count, err)
	}
}

func TestAppointmentCancellationRollsBackBlockWhenAuditFails(t *testing.T) {
	resetDatabase(t)
	ctx := context.Background()
	fixture := createAppointmentSchemaFixture(t, ctx, integrationPool)
	start := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	id, err := fixture.insert(ctx, db.New(integrationPool), start)
	if err != nil {
		t.Fatal(err)
	}
	principal := auth.Principal{Role: "owner", EstablishmentID: fixture.tenant.String(), UserID: uuid.NewString()}
	err = pgx.BeginFunc(ctx, integrationPool, func(tx pgx.Tx) error {
		block, err := insertCancellationBlock(ctx, tx, fixture, start, start.Add(time.Hour))
		if err != nil {
			return err
		}
		_, err = appointments.CancelForBlock(ctx, db.New(tx), principal, appointments.BlockCancellation{
			ProfessionalID: fixture.professional, BlockID: block, AppointmentIDs: []uuid.UUID{id.Bytes}, Reason: "Motivo fictício", ChangedAt: start,
		})
		return err
	})
	assertAppointmentDatabaseError(t, err, "23503")
	var state string
	var blocks, changes int
	err = integrationPool.QueryRow(ctx, `SELECT state,
		(SELECT count(*) FROM professional_schedule_blocks WHERE establishment_id=$1),
		(SELECT count(*) FROM appointment_state_changes WHERE establishment_id=$1)
		FROM appointments WHERE establishment_id=$1 AND id=$2`, fixture.tenant, id).Scan(&state, &blocks, &changes)
	if err != nil || state != "scheduled" || blocks != 0 || changes != 0 {
		t.Fatalf("failed audit left observable writes: %s, %d blocks, %d changes: %v", state, blocks, changes, err)
	}
}

func insertCancellationBlock(ctx context.Context, database db.DBTX, fixture appointmentSchemaFixture, start, end time.Time) (uuid.UUID, error) {
	var block uuid.UUID
	err := database.QueryRow(ctx, `INSERT INTO professional_schedule_blocks (establishment_id,professional_id,starts_at,ends_at,operation_key,created_by)
		VALUES ($1,$2,$3,$4,gen_random_uuid(),$2) RETURNING id`, fixture.tenant, fixture.professional, start, end).Scan(&block)
	return block, err
}
