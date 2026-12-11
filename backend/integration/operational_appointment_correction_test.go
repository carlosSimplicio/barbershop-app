//go:build integration

package integration_test

import (
	"context"
	"maps"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestOperationalCorrectionRestoresTheOriginalSlotAndInvalidatesPublicReplay(t *testing.T) {
	fixture := newPublicCancellationFixture(t)
	assertStatus(t, fixture.cancel(t), http.StatusNoContent)
	assertStatus(t, fixture.cancel(t), http.StatusNoContent)
	path := operationalCorrectionPath(fixture.appointmentID)
	input := correctionInput("0", "scheduled")
	professional := independentClient(t, fixture.owner)
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email": "pro@" + fixture.pair.slug + ".example.test", "password": "senha-temporaria",
	}), http.StatusOK)
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/password/change", map[string]string{
		"new_password": "senha-definitiva",
	}), http.StatusNoContent)
	assertScheduleError(t, professional.request(t, http.MethodPost, path, input), http.StatusForbidden, "forbidden")
	noOp := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, correctionInput("0", "canceled")))
	if noOp.Appointment.State != "canceled" || noOp.Appointment.Version != "0" {
		t.Fatalf("no-op changed appointment: %+v", noOp)
	}
	assertBlockImpactAppointment(t, fixture.appointmentID, "canceled", 1)

	booking := maps.Clone(fixture.input)
	booking["operation_key"] = uuid.NewString()
	other := decodeOperationalAppointment(t, fixture.owner.request(t, http.MethodPost, operationalBookingPath, booking))
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, input), http.StatusConflict, "slot_unavailable")
	assertBlockImpactAppointment(t, fixture.appointmentID, "canceled", 1)
	readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, operationalCancellationPath(other.Appointment.Id), map[string]string{
		"version": "0", "reason": "Liberação para a reserva original",
	}))
	restored := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, input))
	replayed := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, input))
	if restored != replayed || restored.Appointment.Id != fixture.appointmentID || restored.Appointment.State != "scheduled" ||
		restored.Appointment.Version != "1" || !restored.Appointment.StartsAt.Equal(fixture.now.Add(15*time.Minute)) ||
		restored.Terms.PriceCents != 1000 || restored.Terms.DurationMinutes != 30 {
		t.Fatalf("unexpected restore or replay: %+v / %+v", restored, replayed)
	}
	assertScheduleError(t, fixture.cancel(t), http.StatusConflict, "appointment_changed")
	staffCancellation := map[string]string{"version": "1", "reason": "Contato posterior"}
	readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, operationalCancellationPath(fixture.appointmentID), staffCancellation))
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, map[string]string{
		"version": "1", "target_state": "canceled", "reason": "Contato posterior",
	}), http.StatusConflict, "appointment_changed")
	for _, version := range []string{"0", "2"} {
		public := fixture.body()
		public["version"] = version
		assertScheduleError(t, fixture.anonymous.request(t, http.MethodPost, fixture.path+"/cancel", public), http.StatusNotFound, "not_found")
	}
	assertBlockImpactAppointment(t, fixture.appointmentID, "canceled", 3)
	readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, correctionInput("2", "scheduled")))
	public := fixture.body()
	public["version"] = "3"
	for range 2 {
		assertStatus(t, fixture.anonymous.request(t, http.MethodPost, fixture.path+"/cancel", public), http.StatusNoContent)
	}
	assertScheduleError(t, fixture.cancel(t), http.StatusConflict, "appointment_changed")
	assertBlockImpactAppointment(t, fixture.appointmentID, "canceled", 5)
}

func TestOperationalCorrectionEnforcesStateTimeAndReason(t *testing.T) {
	fixture := newPublicCancellationFixture(t)
	path := operationalCorrectionPath(fixture.appointmentID)
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, correctionInput("0", "canceled")), http.StatusConflict, "appointment_changed")
	assertStatus(t, fixture.cancel(t), http.StatusNoContent)
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, completedCorrectionInput("0", "pix")), http.StatusConflict, "appointment_not_started")
	blankReason := correctionInput("0", "no_show")
	blankReason["reason"] = "   "
	assertStatus(t, fixture.owner.request(t, http.MethodPost, path, blankReason), http.StatusBadRequest)
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, correctionInput("0", "no_show")), http.StatusConflict, "appointment_not_started")
	start := fixture.now.Add(15 * time.Minute)
	fixture.clock.Store(start.Unix())
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, correctionInput("0", "scheduled")), http.StatusConflict, "slot_unavailable")
	result := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, correctionInput("0", "no_show")))
	if result.Appointment.Version != "1" || result.Appointment.State != "no_show" {
		t.Fatalf("unexpected correction: %+v", result)
	}
	var reason, role string
	var changedAt time.Time
	err := integrationPool.QueryRow(t.Context(), `SELECT h.reason, h.changed_at, u.role
		FROM appointment_state_changes h JOIN users u ON (u.id, u.establishment_id) = (h.changed_by, h.establishment_id)
		WHERE h.appointment_id = $1 AND h.previous_state = 'canceled' AND h.new_state = 'no_show'`, fixture.appointmentID).
		Scan(&reason, &changedAt, &role)
	if err != nil || reason != "Estado conferido pelo proprietário" || role != "owner" || !changedAt.Equal(start) {
		t.Fatalf("unexpected correction audit: %q %q %s err=%v", reason, role, changedAt, err)
	}
	assertBlockImpactAppointment(t, fixture.appointmentID, "no_show", 2)
}

func TestOperationalCorrectionAndNewBookingCompeteForTheOriginalInterval(t *testing.T) {
	fixture := newPublicCancellationFixture(t)
	assertStatus(t, fixture.cancel(t), http.StatusNoContent)
	path := operationalCorrectionPath(fixture.appointmentID)
	assertStatus(t, fixture.owner.request(t, http.MethodPost, path, correctionInput("invalid", "scheduled")), http.StatusBadRequest)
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
	restore := operationalBookingRequest(t, ctx, fixture.publicBookingFixture, map[string]any{
		"version": "0", "target_state": "scheduled", "reason": "Validado",
	})
	restore.URL.Path = path
	booking := maps.Clone(fixture.input)
	booking["operation_key"] = uuid.NewString()
	correction := startScheduleRequest(fixture.owner.client, restore)
	creation := startScheduleRequest(fixture.anonymous.client, fixture.start(t, ctx, booking))
	waitForBlockedDatabaseQueryCount(t, ctx, "LockProfessionalUser", 2)
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	corrected, created := finishScheduleRequest(t, ctx, correction), finishScheduleRequest(t, ctx, creation)
	if corrected.StatusCode == http.StatusOK {
		readAgendaStateUpdate(t, corrected)
		assertScheduleError(t, created, http.StatusConflict, "slot_unavailable")
		assertBlockImpactAppointment(t, fixture.appointmentID, "scheduled", 2)
	} else {
		decodePublicAppointment(t, created)
		assertScheduleError(t, corrected, http.StatusConflict, "slot_unavailable")
		assertBlockImpactAppointment(t, fixture.appointmentID, "canceled", 1)
	}
}

func operationalCorrectionPath(id uuid.UUID) string {
	return operationalBookingPath + "/" + id.String() + "/state-correction"
}

func completedCorrectionInput(version, method string) map[string]string {
	input := correctionInput(version, "completed")
	if method != "" {
		input["payment_method"] = method
	}
	return input
}

func correctionInput(version, target string) map[string]string {
	return map[string]string{"version": version, "target_state": target, "reason": " Estado conferido pelo proprietário "}
}
