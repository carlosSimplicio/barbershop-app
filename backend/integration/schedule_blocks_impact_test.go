//go:build integration

package integration_test

import (
	"context"
	"maps"
	"net/http"
	"testing"
	"time"

	api "barbershop-app/backend/openapi/generated"

	"github.com/google/uuid"
)

type blockImpactResponse struct {
	Code      string `json:"code"`
	Count     int    `json:"affected_count"`
	Reference string `json:"impact_reference"`
}

func readBlockImpact(t *testing.T, response *http.Response, count int) blockImpactResponse {
	t.Helper()
	assertStatus(t, response, http.StatusConflict)
	if response.Header.Get("Cache-Control") != "private, no-store" {
		t.Fatal("impact response is cacheable")
	}
	var impact blockImpactResponse
	decodeJSON(t, response, &impact)
	if impact.Code != "appointment_impact" || impact.Count != count || impact.Reference == "" {
		t.Fatalf("unexpected impact: %+v", impact)
	}
	return impact
}

func blockImpactConfirmation(impact blockImpactResponse, decision, justification string) map[string]string {
	input := map[string]string{"reference": impact.Reference, "decision": decision}
	if justification != "" {
		input["justification"] = justification
	}
	return input
}

func seedBlockImpactAppointment(t *testing.T, pair availabilityPair, start time.Time) uuid.UUID {
	t.Helper()
	seedAvailabilityAppointment(t, pair, start, start.Add(30*time.Minute), "scheduled")
	var id uuid.UUID
	err := integrationPool.QueryRow(context.Background(), `SELECT id FROM appointments WHERE establishment_id=$1 AND professional_id=$2 AND starts_at=$3 AND state='scheduled'`, pair.establishmentID, pair.professionalID, start).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func assertBlockImpactAppointment(t *testing.T, id uuid.UUID, expectedState string, expectedHistory int) {
	t.Helper()
	var state string
	var changes int
	err := integrationPool.QueryRow(context.Background(), `SELECT state,(SELECT count(*) FROM appointment_state_changes WHERE appointment_id=$1) FROM appointments WHERE id=$1`, id).Scan(&state, &changes)
	if err != nil || state != expectedState || changes != expectedHistory {
		t.Fatalf("appointment state=%q audit=%d: %v", state, changes, err)
	}
}

func TestScheduleBlockCreateRequiresADecisionForAffectedAppointments(t *testing.T) {
	for _, test := range []struct {
		decision, state string
		history         int
	}{{"keep_all", "scheduled", 0}, {"cancel_all", "canceled", 1}} {
		t.Run(test.decision, func(t *testing.T) {
			app := newTestApplication(t)
			pair := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, true)
			path := scheduleBlocksPath(pair.professionalID)
			input := scheduleBlockInput(t, saoPauloScheduleZone)
			start, err := time.Parse(time.RFC3339, input["starts_at"].(string))
			if err != nil {
				t.Fatal(err)
			}
			appointment := seedBlockImpactAppointment(t, pair, start.Add(time.Hour))
			impact := readBlockImpact(t, app.request(t, http.MethodPost, path, input), 1)
			assertNoScheduleBlocks(t, pair.professionalID)
			assertBlockImpactAppointment(t, appointment, "scheduled", 0)
			missingReason := maps.Clone(input)
			missingReason["impact_confirmation"] = blockImpactConfirmation(impact, "cancel_all", "")
			assertScheduleError(t, app.request(t, http.MethodPost, path, missingReason), http.StatusBadRequest, "validation_failed")
			input["impact_confirmation"] = blockImpactConfirmation(impact, test.decision, map[string]string{"cancel_all": "Ajuste fictício"}[test.decision])
			created := decodeScheduleBlock(t, app.request(t, http.MethodPost, path, input), http.StatusCreated)
			replay := decodeScheduleBlock(t, app.request(t, http.MethodPost, path, input), http.StatusCreated)
			if created.ID != replay.ID {
				t.Fatal("confirmation replay created another block")
			}
			assertBlockImpactAppointment(t, appointment, test.state, test.history)
		})
	}
}

func TestScheduleBlockCreateRequiresANewDecisionWhenAffectedSetChanges(t *testing.T) {
	app := newTestApplication(t)
	pair := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, true)
	path := scheduleBlocksPath(pair.professionalID)
	input := scheduleBlockInput(t, saoPauloScheduleZone)
	start, err := time.Parse(time.RFC3339, input["starts_at"].(string))
	if err != nil {
		t.Fatal(err)
	}
	first := seedBlockImpactAppointment(t, pair, start.Add(time.Hour))
	old := readBlockImpact(t, app.request(t, http.MethodPost, path, input), 1)
	if _, err := integrationPool.Exec(context.Background(), `UPDATE appointments SET state='canceled' WHERE id=$1`, first); err != nil {
		t.Fatal(err)
	}
	second := seedBlockImpactAppointment(t, pair, start.Add(2*time.Hour))
	input["impact_confirmation"] = blockImpactConfirmation(old, "cancel_all", "Ajuste fictício")
	updated := readBlockImpact(t, app.request(t, http.MethodPost, path, input), 1)
	if old.Reference == updated.Reference {
		t.Fatal("impact reference did not bind the affected set")
	}
	assertNoScheduleBlocks(t, pair.professionalID)
	assertBlockImpactAppointment(t, second, "scheduled", 0)
	input["impact_confirmation"] = blockImpactConfirmation(updated, "cancel_all", "Ajuste fictício")
	decodeScheduleBlock(t, app.request(t, http.MethodPost, path, input), http.StatusCreated)
	assertBlockImpactAppointment(t, second, "canceled", 1)
}

func TestScheduleBlockConfirmationAppliesWhenNoAppointmentRemainsAffected(t *testing.T) {
	for _, decision := range []string{"keep_all", "cancel_all"} {
		t.Run("create "+decision, func(t *testing.T) {
			app := newTestApplication(t)
			pair := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, true)
			path := scheduleBlocksPath(pair.professionalID)
			input := scheduleBlockInput(t, saoPauloScheduleZone)
			start, err := time.Parse(time.RFC3339, input["starts_at"].(string))
			if err != nil {
				t.Fatal(err)
			}
			appointment := seedBlockImpactAppointment(t, pair, start.Add(time.Hour))
			impact := readBlockImpact(t, app.request(t, http.MethodPost, path, input), 1)
			if _, err := integrationPool.Exec(context.Background(), `UPDATE appointments SET state='canceled' WHERE id=$1`, appointment); err != nil {
				t.Fatal(err)
			}
			input["impact_confirmation"] = blockImpactConfirmation(impact, decision, map[string]string{"cancel_all": "Ajuste fictício"}[decision])
			created := decodeScheduleBlock(t, app.request(t, http.MethodPost, path, input), http.StatusCreated)
			replay := decodeScheduleBlock(t, app.request(t, http.MethodPost, path, input), http.StatusCreated)
			if created.ID != replay.ID {
				t.Fatal("confirmation replay created another block")
			}
			assertBlockImpactAppointment(t, appointment, "canceled", 0)
		})
		t.Run("edit "+decision, func(t *testing.T) {
			app, pair, created := newBlockEditImpactFixture(t)
			appointment := seedBlockImpactAppointment(t, pair, created.End.Add(time.Minute))
			path := scheduleBlockPath(pair.professionalID, created.ID)
			end := created.End.Add(time.Hour)
			change := map[string]any{"ends_at": localBlockTime(t, end)}
			impact := readBlockImpact(t, app.request(t, http.MethodPatch, path, change), 1)
			if _, err := integrationPool.Exec(context.Background(), `UPDATE appointments SET state='canceled' WHERE id=$1`, appointment); err != nil {
				t.Fatal(err)
			}
			change["impact_confirmation"] = blockImpactConfirmation(impact, decision, map[string]string{"cancel_all": "Ajuste fictício"}[decision])
			for range 2 {
				edited := decodeScheduleBlock(t, app.request(t, http.MethodPatch, path, change), http.StatusOK)
				if !edited.End.Equal(end) {
					t.Fatalf("edit was not applied: %+v", edited)
				}
			}
			if revisionCount(t, created.ID) != 1 {
				t.Fatal("confirmed replay repeated the revision")
			}
			assertBlockImpactAppointment(t, appointment, "canceled", 0)
		})
	}
}

func TestScheduleBlockCreateRollsBackWhenAnAppointmentCannotBeAudited(t *testing.T) {
	app := newTestApplication(t)
	pair := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, true)
	path := scheduleBlocksPath(pair.professionalID)
	input := scheduleBlockInput(t, saoPauloScheduleZone)
	start, err := time.Parse(time.RFC3339, input["starts_at"].(string))
	if err != nil {
		t.Fatal(err)
	}
	appointment := seedBlockImpactAppointment(t, pair, start.Add(time.Hour))
	impact := readBlockImpact(t, app.request(t, http.MethodPost, path, input), 1)
	ctx := context.Background()
	if _, err := integrationPool.Exec(ctx, `ALTER TABLE appointment_state_changes ADD CONSTRAINT reject_test_block_impact_audit CHECK (false)`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := integrationPool.Exec(ctx, `ALTER TABLE appointment_state_changes DROP CONSTRAINT reject_test_block_impact_audit`); err != nil {
			t.Error(err)
		}
	})
	input["impact_confirmation"] = blockImpactConfirmation(impact, "cancel_all", "Ajuste fictício")
	assertScheduleError(t, app.request(t, http.MethodPost, path, input), http.StatusInternalServerError, "internal_error")
	assertNoScheduleBlocks(t, pair.professionalID)
	assertBlockImpactAppointment(t, appointment, "scheduled", 0)
}

func TestScheduleBlockCreateFindsPublicAppointmentCommittedWhileWaiting(t *testing.T) {
	app := newTestApplication(t)
	pair := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, true)
	blockInput := scheduleBlockInput(t, saoPauloScheduleZone)
	start, err := time.Parse(time.RFC3339, blockInput["starts_at"].(string))
	if err != nil {
		t.Fatal(err)
	}
	weekday := int((start.Weekday()+6)%7) + 1
	saveSchedule(t, app, pair.professionalID, []api.ProfessionalWorkPeriod{{Weekday: weekday, StartTime: "09:00", EndTime: "10:00"}})
	booking := publicBookingFixture{anonymous: independentClient(t, app), path: "/api/v1/public/establishments/" + pair.slug + "/appointments"}
	bookingInput := map[string]any{"operation_key": uuid.NewString(), "service_id": pair.serviceID, "professional_id": pair.professionalID,
		"starts_at": start.Add(9 * time.Hour).UTC().Format(time.RFC3339), "time_zone": saoPauloScheduleZone,
		"expected_price_cents": 1000, "expected_duration_minutes": 30, "name": "Pessoa Fictícia", "phone": "1100000000"}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	gate, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback(context.Background())
	if _, err := gate.Exec(ctx, `LOCK TABLE appointments IN SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	publicRequest := startScheduleRequest(booking.anonymous.client, booking.start(t, ctx, bookingInput))
	waitForBlockedDatabaseQuery(t, ctx, "InsertAppointment")
	blockRequest := startScheduleRequest(app.client, scheduleBlockRequest(t, ctx, app, http.MethodPost, scheduleBlocksPath(pair.professionalID), blockInput))
	waitForBlockedDatabaseQuery(t, ctx, "LockProfessionalUser")
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	booked := decodePublicAppointment(t, finishScheduleRequest(t, ctx, publicRequest))
	readBlockImpact(t, finishScheduleRequest(t, ctx, blockRequest), 1)
	assertBlockImpactAppointment(t, uuid.MustParse(booked["id"].(string)), "scheduled", 0)
	if page := readScheduleBlocks(t, app, pair.professionalID, ""); len(page.Items) != 0 {
		t.Fatal("impact preview persisted the block")
	}
}

func TestScheduleBlockEditConfirmsImpactForTheEffectiveInterval(t *testing.T) {
	for _, test := range []struct {
		decision, state string
		history         int
	}{{"keep_all", "scheduled", 0}, {"cancel_all", "canceled", 1}} {
		t.Run(test.decision, func(t *testing.T) {
			app, pair, created := newBlockEditImpactFixture(t)
			start := time.Now().UTC().Truncate(time.Minute).Add(-time.Hour)
			if _, err := integrationPool.Exec(context.Background(), `UPDATE professional_schedule_blocks SET starts_at=$2 WHERE id=$1`, created.ID, start); err != nil {
				t.Fatal(err)
			}
			appointment := seedBlockImpactAppointment(t, pair, created.End.Add(time.Minute))
			end := created.End.Add(time.Hour)
			path := scheduleBlockPath(pair.professionalID, created.ID)
			change := map[string]any{"ends_at": localBlockTime(t, end)}
			impact := readBlockImpact(t, app.request(t, http.MethodPatch, path, change), 1)
			if revisionCount(t, created.ID) != 0 {
				t.Fatal("impact preview wrote a revision")
			}
			justification := ""
			if test.decision == "cancel_all" {
				justification = "Ajuste fictício"
			}
			change["impact_confirmation"] = blockImpactConfirmation(impact, test.decision, justification)
			for range 2 {
				edited := decodeScheduleBlock(t, app.request(t, http.MethodPatch, path, change), http.StatusOK)
				if !edited.Start.Equal(start) || !edited.End.Equal(end) || edited.Status != "ongoing" {
					t.Fatalf("invalid ongoing edit: %+v", edited)
				}
			}
			assertBlockImpactAppointment(t, appointment, test.state, test.history)
			if revisionCount(t, created.ID) != 1 {
				t.Fatal("confirmed replay repeated the revision")
			}
		})
	}
}

func TestScheduleBlockEditRefreshesImpactAfterARoundTripVersionChange(t *testing.T) {
	app, pair, created := newBlockEditImpactFixture(t)
	appointment := seedBlockImpactAppointment(t, pair, created.End.Add(time.Minute))
	path := scheduleBlockPath(pair.professionalID, created.ID)
	change := map[string]any{"ends_at": localBlockTime(t, created.End.Add(time.Hour))}
	old := readBlockImpact(t, app.request(t, http.MethodPatch, path, change), 1)
	decodeScheduleBlock(t, app.request(t, http.MethodPatch, path, map[string]any{"reason": "Ajuste fictício"}), http.StatusOK)
	decodeScheduleBlock(t, app.request(t, http.MethodPatch, path, map[string]any{"reason": nil}), http.StatusOK)
	change["impact_confirmation"] = blockImpactConfirmation(old, "cancel_all", "Ajuste fictício")
	fresh := readBlockImpact(t, app.request(t, http.MethodPatch, path, change), 1)
	if fresh.Reference == old.Reference || revisionCount(t, created.ID) != 2 {
		t.Fatal("old decision survived a change in block version")
	}
	assertBlockImpactAppointment(t, appointment, "scheduled", 0)
	change["impact_confirmation"] = blockImpactConfirmation(fresh, "cancel_all", "Ajuste fictício")
	decodeScheduleBlock(t, app.request(t, http.MethodPatch, path, change), http.StatusOK)
	assertBlockImpactAppointment(t, appointment, "canceled", 1)
	if revisionCount(t, created.ID) != 3 {
		t.Fatal("expected only one confirmed edit")
	}
}

func TestScheduleBlockEditRejectsAnOldVersionWhenNoAppointmentRemainsAffected(t *testing.T) {
	app, pair, created := newBlockEditImpactFixture(t)
	appointment := seedBlockImpactAppointment(t, pair, created.End.Add(time.Minute))
	path := scheduleBlockPath(pair.professionalID, created.ID)
	proposedEnd := created.End.Add(time.Hour)
	change := map[string]any{"ends_at": localBlockTime(t, proposedEnd)}
	old := readBlockImpact(t, app.request(t, http.MethodPatch, path, change), 1)

	currentEnd := created.End.Add(-15 * time.Minute)
	decodeScheduleBlock(t, app.request(t, http.MethodPatch, path, map[string]any{
		"ends_at": localBlockTime(t, currentEnd), "reason": "Alteração em outra sessão",
	}), http.StatusOK)
	cancelingBlock := scheduleBlockInput(t, saoPauloScheduleZone)
	cancelingBlock["starts_at"] = localBlockTime(t, created.End)
	cancelingBlock["ends_at"] = localBlockTime(t, proposedEnd)
	createPath := scheduleBlocksPath(pair.professionalID)
	impact := readBlockImpact(t, app.request(t, http.MethodPost, createPath, cancelingBlock), 1)
	cancelingBlock["impact_confirmation"] = blockImpactConfirmation(impact, "cancel_all", "Ajuste fictício")
	decodeScheduleBlock(t, app.request(t, http.MethodPost, createPath, cancelingBlock), http.StatusCreated)

	change["impact_confirmation"] = blockImpactConfirmation(old, "keep_all", "")
	response := app.request(t, http.MethodPatch, path, change)
	assertStatus(t, response, http.StatusConflict)
	if response.Header.Get("Cache-Control") != "private, no-store" {
		t.Fatal("conflicting block snapshot is cacheable")
	}
	var conflict struct {
		Code         string               `json:"code"`
		CurrentBlock *scheduleBlockResult `json:"current_block"`
	}
	decodeJSON(t, response, &conflict)
	current := conflict.CurrentBlock
	if conflict.Code != "block_changed" || current == nil || current.ID != created.ID ||
		!current.Start.Equal(created.Start) || !current.End.Equal(currentEnd) ||
		current.Reason == nil || *current.Reason != "Alteração em outra sessão" || current.Status != "upcoming" {
		t.Fatalf("expected the current block in the conflict, got %+v", current)
	}
	if revisionCount(t, created.ID) != 1 {
		t.Fatal("stale confirmation wrote a revision")
	}
	assertBlockImpactAppointment(t, appointment, "canceled", 1)
}

func TestScheduleBlockEditIgnoresAnAppointmentOutsideTheNewInterval(t *testing.T) {
	app, pair, created := newBlockEditImpactFixture(t)
	appointment := seedBlockImpactAppointment(t, pair, created.Start.Add(30*time.Minute))
	end := created.Start.Add(30 * time.Minute)
	updated := decodeScheduleBlock(t, app.request(t, http.MethodPatch, scheduleBlockPath(pair.professionalID, created.ID), map[string]any{"ends_at": localBlockTime(t, end)}), http.StatusOK)
	if !updated.End.Equal(end) || revisionCount(t, created.ID) != 1 {
		t.Fatal("valid shortening was not applied")
	}
	assertBlockImpactAppointment(t, appointment, "scheduled", 0)
}

func TestScheduleBlockEditRollsBackImpactAndRevisionIfAuditFails(t *testing.T) {
	app, pair, created := newBlockEditImpactFixture(t)
	appointment := seedBlockImpactAppointment(t, pair, created.End.Add(time.Minute))
	path := scheduleBlockPath(pair.professionalID, created.ID)
	change := map[string]any{"ends_at": localBlockTime(t, created.End.Add(time.Hour))}
	impact := readBlockImpact(t, app.request(t, http.MethodPatch, path, change), 1)
	ctx := context.Background()
	if _, err := integrationPool.Exec(ctx, `ALTER TABLE appointment_state_changes ADD CONSTRAINT reject_test_edit_impact CHECK (false)`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := integrationPool.Exec(ctx, `ALTER TABLE appointment_state_changes DROP CONSTRAINT reject_test_edit_impact`); err != nil {
			t.Error(err)
		}
	})
	change["impact_confirmation"] = blockImpactConfirmation(impact, "cancel_all", "Ajuste fictício")
	assertScheduleError(t, app.request(t, http.MethodPatch, path, change), http.StatusInternalServerError, "internal_error")
	page := readScheduleBlocks(t, app, pair.professionalID, "")
	if revisionCount(t, created.ID) != 0 || len(page.Items) != 1 || !page.Items[0].End.Equal(created.End) {
		t.Fatal("failed edit persisted a revision or interval")
	}
	assertBlockImpactAppointment(t, appointment, "scheduled", 0)
}

func TestScheduleBlockEditSerializesConcurrentConfirmations(t *testing.T) {
	app, pair, created := newBlockEditImpactFixture(t)
	appointment := seedBlockImpactAppointment(t, pair, created.End.Add(time.Minute))
	path := scheduleBlockPath(pair.professionalID, created.ID)
	change := map[string]any{"ends_at": localBlockTime(t, created.End.Add(time.Hour))}
	impact := readBlockImpact(t, app.request(t, http.MethodPatch, path, change), 1)
	change["impact_confirmation"] = blockImpactConfirmation(impact, "cancel_all", "Ajuste fictício")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	gate, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback(context.Background())
	if _, err := gate.Exec(ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, pair.professionalID); err != nil {
		t.Fatal(err)
	}
	first := startScheduleRequest(app.client, scheduleBlockRequest(t, ctx, app, http.MethodPatch, path, change))
	second := startScheduleRequest(app.client, scheduleBlockRequest(t, ctx, app, http.MethodPatch, path, change))
	waitForBlockedDatabaseQueryCount(t, ctx, "LockProfessionalUser", 2)
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	one := decodeScheduleBlock(t, finishScheduleRequest(t, ctx, first), http.StatusOK)
	two := decodeScheduleBlock(t, finishScheduleRequest(t, ctx, second), http.StatusOK)
	if one.ID != two.ID || !one.End.Equal(two.End) || revisionCount(t, created.ID) != 1 {
		t.Fatal("concurrent edit confirmed more than one revision")
	}
	assertBlockImpactAppointment(t, appointment, "canceled", 1)
}

func newBlockEditImpactFixture(t *testing.T) (*testApplication, availabilityPair, scheduleBlockResult) {
	t.Helper()
	app := newTestApplication(t)
	pair := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, true)
	input := scheduleBlockInput(t, saoPauloScheduleZone)
	start, err := time.Parse(time.RFC3339, input["starts_at"].(string))
	if err != nil {
		t.Fatal(err)
	}
	input["ends_at"] = localBlockTime(t, start.Add(time.Hour))
	created := decodeScheduleBlock(t, app.request(t, http.MethodPost, scheduleBlocksPath(pair.professionalID), input), http.StatusCreated)
	return app, pair, created
}
