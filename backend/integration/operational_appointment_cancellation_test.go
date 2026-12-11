//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestOperationalCancellationRejectsMalformedJustification(t *testing.T) {
	fixture := newPublicCancellationFixture(t)
	request := operationalBookingRequest(t, t.Context(), fixture.publicBookingFixture, nil)
	request.URL.Path = operationalCancellationPath(fixture.appointmentID)
	body := []byte("{\"version\":\"0\",\"reason\":\"\xff\"}")
	request.Body = io.NopCloser(bytes.NewReader(body))
	request.ContentLength = int64(len(body))
	response, err := fixture.owner.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	assertScheduleError(t, response, http.StatusBadRequest, "validation_failed")
	assertBlockImpactAppointment(t, fixture.appointmentID, "scheduled", 0)
}

func TestOperationalAppointmentCancellationAuditsReasonEvenAfterStart(t *testing.T) {
	fixture := newPublicCancellationFixture(t)
	path := operationalCancellationPath(fixture.appointmentID)
	owner := fixture.owner
	fixture.clock.Store(fixture.now.Add(time.Hour).Unix())
	assertStatus(t, owner.request(t, http.MethodPost, path, map[string]string{"version": "0", "reason": " 	 "}), http.StatusBadRequest)
	otherEmail := "agenda-outra@example.test"
	createServicesProfessional(t, owner, "Outra profissional", otherEmail)
	other := independentClient(t, owner)
	assertStatus(t, other.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email": otherEmail, "password": "senha-temporaria",
	}), http.StatusOK)
	assertStatus(t, other.request(t, http.MethodPost, "/api/v1/auth/password/change", map[string]string{
		"new_password": "senha-definitiva",
	}), http.StatusNoContent)
	input := map[string]string{"version": "0", "reason": " Pedido recebido pela equipe "}
	assertScheduleError(t, other.request(t, http.MethodPost, path, input), http.StatusNotFound, "appointment_not_found")
	first := readAgendaStateUpdate(t, owner.request(t, http.MethodPost, path, input))
	replay := readAgendaStateUpdate(t, owner.request(t, http.MethodPost, path, input))
	if first != replay || first.Appointment.Id != fixture.appointmentID || first.Appointment.Version != "1" ||
		first.Appointment.State != "canceled" || !first.Appointment.StartsAt.Equal(fixture.now.Add(15*time.Minute)) {
		t.Fatalf("unexpected cancellation or replay: %+v / %+v", first, replay)
	}
	assertScheduleError(t, owner.request(t, http.MethodPost, path, map[string]string{"version": "0", "reason": "Outra justificativa"}),
		http.StatusConflict, "appointment_changed")
	var changedAt time.Time
	var reason, role string
	err := integrationPool.QueryRow(t.Context(), `SELECT h.reason, h.changed_at, u.role
		FROM appointment_state_changes AS h JOIN users AS u ON (u.id, u.establishment_id) = (h.changed_by, h.establishment_id)
		WHERE h.appointment_id = $1 AND h.previous_state = 'scheduled' AND h.new_state = 'canceled'
		  AND h.block_id IS NULL AND h.client_id IS NULL`, fixture.appointmentID).Scan(&reason, &changedAt, &role)
	if err != nil || reason != "Pedido recebido pela equipe" || !changedAt.Equal(fixture.now.Add(time.Hour)) || role != "owner" {
		t.Fatalf("unexpected cancellation audit: %q %s %q err=%v", reason, changedAt, role, err)
	}
	assertBlockImpactAppointment(t, fixture.appointmentID, "canceled", 1)
	expireAvailabilityTrialAt(t, fixture.pair, time.Now().Add(-time.Minute))
	assertScheduleError(t, owner.request(t, http.MethodPost, path, input), http.StatusForbidden, "read_only")
}

func TestOperationalAndPublicCancellationWriteOnlyOneAuditEntry(t *testing.T) {
	fixture := newPublicCancellationFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	gate, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback(context.Background())
	if _, err := gate.Exec(ctx, "SELECT id FROM establishments WHERE id = $1 FOR UPDATE", fixture.pair.establishmentID); err != nil {
		t.Fatal(err)
	}
	request := operationalBookingRequest(t, ctx, fixture.publicBookingFixture, map[string]any{"version": "0", "reason": "Solicitação registrada"})
	request.URL.Path = operationalCancellationPath(fixture.appointmentID)
	internal := startScheduleRequest(fixture.owner.client, request)
	public := startScheduleRequest(fixture.anonymous.client, fixture.startCancel(t, ctx))
	waitForBlockedDatabaseQuery(t, ctx, "LockEstablishmentOperationalWrite")
	waitForBlockedDatabaseQuery(t, ctx, "LockEstablishmentForPublicCancellation")
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	inside, outside := finishScheduleRequest(t, ctx, internal), finishScheduleRequest(t, ctx, public)
	if inside.StatusCode == http.StatusOK {
		readAgendaStateUpdate(t, inside)
		assertScheduleError(t, outside, http.StatusNotFound, "not_found")
	} else {
		assertStatus(t, outside, http.StatusNoContent)
		assertScheduleError(t, inside, http.StatusConflict, "appointment_changed")
	}
	assertBlockImpactAppointment(t, fixture.appointmentID, "canceled", 1)
}

func operationalCancellationPath(appointmentID uuid.UUID) string {
	return operationalBookingPath + "/" + appointmentID.String() + "/cancellation"
}

func readAgendaStateUpdate(t *testing.T, response *http.Response) operationalBookingConfirmation {
	t.Helper()
	assertStatus(t, response, http.StatusOK)
	assertAvailabilityNoStore(t, response)
	var confirmed operationalBookingConfirmation
	decodeJSON(t, response, &confirmed)
	return confirmed
}
