//go:build integration

package integration_test

import (
	"context"
	"maps"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestStateCorrectionMovesAnAppointmentInAndOutOfCompleted(t *testing.T) {
	fixture, completedAt := newCompletedFixture(t, commissionBody("percentage", "rate_basis_points", 1000))
	path := operationalCorrectionPath(fixture.appointmentID)
	leftAt := completedAt.Add(time.Hour)
	fixture.clock.Store(leftAt.Unix())

	for _, test := range []map[string]any{
		{"version": "1", "target_state": "no_show", "reason": "Motivo", "payment_method": "pix"},
		{"version": "1", "target_state": "canceled", "reason": "Motivo", "charged_amount_cents": 0},
	} {
		assertStatus(t, fixture.owner.request(t, http.MethodPost, path, test), http.StatusBadRequest)
	}
	// The state is already right, but this route must not silently ignore another receipt.
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, completedCorrectionInput("1", "cash")), http.StatusConflict, "appointment_changed")
	unchanged := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, completedCorrectionInput("1", "pix")))
	if unchanged.Appointment.Version != "1" {
		t.Fatalf("unchanged state advanced the version: %+v", unchanged)
	}

	left := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, correctionInput("1", "no_show")))
	replay := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, correctionInput("1", "no_show")))
	if left.Appointment.State != "no_show" || left.Appointment.Version != "2" || left.Appointment.Completion != nil || !reflect.DeepEqual(left, replay) {
		t.Fatalf("unexpected correction out of completed: %+v / %+v", left, replay)
	}
	assertCurrentRecordCount(t, fixture.appointmentID, 0)
	var reason, role string
	var voidVersion, changeVersion int64
	var voidedAt, changedAt time.Time
	err := integrationPool.QueryRow(t.Context(), `SELECT r.void_reason, u.role, r.voided_at, c.changed_at, r.voided_schedule_version, c.new_schedule_version
		FROM service_records r JOIN users u ON u.id = r.voided_by
		JOIN appointment_state_changes c ON c.appointment_id = r.appointment_id AND c.previous_state = 'completed'
			AND c.changed_by = r.voided_by AND c.reason = r.void_reason
		WHERE r.appointment_id = $1`, fixture.appointmentID).Scan(&reason, &role, &voidedAt, &changedAt, &voidVersion, &changeVersion)
	if err != nil || reason != "Estado conferido pelo proprietário" || role != "owner" || !voidedAt.Equal(leftAt) || !changedAt.Equal(leftAt) ||
		voidVersion != 2 || voidVersion != changeVersion {
		t.Fatalf("unexpected void: %q %s %s %s voidVersion=%d changeVersion=%d err=%v", reason, role, voidedAt, changedAt, voidVersion, changeVersion, err)
	}

	// Returning to completed recognizes revenue now, under the commission now in force.
	assertStatus(t, fixture.owner.request(t, http.MethodPut, "/api/v1/professionals/"+fixture.pair.professionalID+"/commission",
		commissionBody("percentage", "rate_basis_points", 2000)), http.StatusOK)
	returnedAt := leftAt.Add(24 * time.Hour)
	fixture.clock.Store(returnedAt.Unix())
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, completedCorrectionInput("2", "")), http.StatusBadRequest, "validation_failed")
	input := map[string]any{"version": "2", "target_state": "completed", "reason": "Cliente compareceu", "charged_amount_cents": 600, "payment_method": "cash"}
	returned := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, input))
	assertCompletion(t, returned, 600, 120, "cash", returnedAt)
	if returned.Appointment.Version != "3" || returned.Appointment.Completion.VoidedAt != nil || returned.Appointment.PriceCents != 1000 {
		t.Fatalf("unexpected correction to completed: %+v", returned)
	}
	if replay := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, input)); !reflect.DeepEqual(returned, replay) {
		t.Fatalf("unexpected replay: %+v", replay)
	}
	changed := maps.Clone(input)
	changed["charged_amount_cents"] = 700
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, changed), http.StatusConflict, "appointment_changed")
	assertServiceRecordCount(t, fixture.appointmentID, 2)
	assertCurrentRecordCount(t, fixture.appointmentID, 1)
}

func TestStateCorrectionKeepsAnEarlierVoid(t *testing.T) {
	fixture, completedAt := newCompletedFixture(t, commissionBody("percentage", "rate_basis_points", 1000))
	readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, completionVoidPath(fixture.appointmentID), completionVoidInput("1")))
	path := operationalCorrectionPath(fixture.appointmentID)
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, completedCorrectionInput("2", "pix")), http.StatusConflict, "appointment_changed")
	fixture.clock.Store(completedAt.Add(time.Hour).Unix())
	readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, correctionInput("2", "canceled")))
	var reason string
	var voidedAt time.Time
	err := integrationPool.QueryRow(t.Context(), "SELECT void_reason, voided_at FROM service_records WHERE appointment_id = $1", fixture.appointmentID).Scan(&reason, &voidedAt)
	if err != nil || reason != "Lançado por engano" || !voidedAt.Equal(completedAt) {
		t.Fatalf("the state correction rewrote the void: %q %s err=%v", reason, voidedAt, err)
	}
	// The canceled state no longer allows recovering the void.
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, completionVoidPath(fixture.appointmentID), completionVoidInput("1")), http.StatusConflict, "appointment_changed")
}

func TestStateCorrectionCompletesAFreeOrReplacedReservation(t *testing.T) {
	fixture := newPublicCancellationFixture(t)
	assertStatus(t, fixture.cancel(t), http.StatusNoContent)
	booking := maps.Clone(fixture.input)
	booking["operation_key"] = uuid.NewString()
	decodeOperationalAppointment(t, fixture.owner.request(t, http.MethodPost, operationalBookingPath, booking))
	runLookupSQL(t, "UPDATE appointments SET price_cents = 0 WHERE id = $1", fixture.appointmentID)
	at := fixture.now.Add(time.Hour)
	fixture.clock.Store(at.Unix())
	path := operationalCorrectionPath(fixture.appointmentID)
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, completedCorrectionInput("0", "pix")), http.StatusBadRequest, "validation_failed")
	corrected := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, completedCorrectionInput("0", "")))
	assertCompletion(t, corrected, 0, 0, "", at)
}

func TestStateCorrectionFailureKeepsBothSides(t *testing.T) {
	fixture, _ := newCompletedFixture(t, commissionBody("percentage", "rate_basis_points", 1000))
	path := operationalCorrectionPath(fixture.appointmentID)
	const constraint = "refuse_test_record"
	drop := "ALTER TABLE service_records DROP CONSTRAINT IF EXISTS " + constraint
	t.Cleanup(func() {
		if _, err := integrationPool.Exec(context.Background(), drop); err != nil {
			t.Error(err)
		}
	})
	runLookupSQL(t, "ALTER TABLE service_records ADD CONSTRAINT "+constraint+" CHECK (false) NOT VALID")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, correctionInput("1", "no_show")), http.StatusInternalServerError, "internal_error")
	assertAppointmentVersion(t, fixture.appointmentID, "completed", 1)
	assertCurrentRecordCount(t, fixture.appointmentID, 1)
	runLookupSQL(t, drop)
	readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, correctionInput("1", "no_show")))
	runLookupSQL(t, "ALTER TABLE service_records ADD CONSTRAINT "+constraint+" CHECK (false) NOT VALID")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, completedCorrectionInput("2", "pix")), http.StatusInternalServerError, "internal_error")
	assertAppointmentVersion(t, fixture.appointmentID, "no_show", 2)
	assertCurrentRecordCount(t, fixture.appointmentID, 0)
}

func TestStateCorrectionAndReceiptCorrectionCompeteForTheSameVersion(t *testing.T) {
	fixture, _ := newCompletedFixture(t, commissionBody("percentage", "rate_basis_points", 1000))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	gate, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback(context.Background())
	if _, err := gate.Exec(ctx, "SELECT id FROM users WHERE id = $1 FOR UPDATE", fixture.pair.professionalID); err != nil {
		t.Fatal(err)
	}
	state := operationalBookingRequest(t, ctx, fixture.publicBookingFixture, map[string]any{"version": "1", "target_state": "canceled", "reason": "Motivo"})
	state.URL.Path = operationalCorrectionPath(fixture.appointmentID)
	receipt := operationalBookingRequest(t, ctx, fixture.publicBookingFixture, completionCorrectionInput("1", 500, "cash"))
	receipt.URL.Path = completionCorrectionPath(fixture.appointmentID)
	first, second := startScheduleRequest(fixture.owner.client, state), startScheduleRequest(fixture.owner.client, receipt)
	waitForBlockedDatabaseQueryCount(t, ctx, "LockProfessionalUser", 2)
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	stateResponse, receiptResponse := finishScheduleRequest(t, ctx, first), finishScheduleRequest(t, ctx, second)
	if stateResponse.StatusCode == http.StatusOK {
		readAgendaStateUpdate(t, stateResponse)
		assertScheduleError(t, receiptResponse, http.StatusConflict, "appointment_changed")
		assertAppointmentVersion(t, fixture.appointmentID, "canceled", 2)
		assertCurrentRecordCount(t, fixture.appointmentID, 0)
	} else {
		readAgendaStateUpdate(t, receiptResponse)
		assertScheduleError(t, stateResponse, http.StatusConflict, "appointment_changed")
		assertAppointmentVersion(t, fixture.appointmentID, "completed", 2)
		assertCurrentRecordCount(t, fixture.appointmentID, 1)
	}
}
