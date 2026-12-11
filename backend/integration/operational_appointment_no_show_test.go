//go:build integration

package integration_test

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestOperationalNoShowStartsAtScheduledInstant(t *testing.T) {
	fixture := newPublicCancellationFixture(t)
	start := fixture.now.Add(15 * time.Minute)
	path := operationalBookingPath + "/" + fixture.appointmentID.String() + "/no-show"
	input := map[string]string{"version": "0"}
	professional := independentClient(t, fixture.owner)
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email": "pro@" + fixture.pair.slug + ".example.test", "password": "senha-temporaria",
	}), http.StatusOK)
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/password/change", map[string]string{
		"new_password": "senha-definitiva",
	}), http.StatusNoContent)
	fixture.clock.Store(start.Add(-time.Second).Unix())
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, input), http.StatusConflict, "appointment_not_started")
	assertBlockImpactAppointment(t, fixture.appointmentID, "scheduled", 0)
	fixture.clock.Store(start.Unix())
	otherEmail := "outra-falta@example.test"
	createServicesProfessional(t, fixture.owner, "Outra profissional", otherEmail)
	other := independentClient(t, fixture.owner)
	assertStatus(t, other.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email": otherEmail, "password": "senha-temporaria",
	}), http.StatusOK)
	assertStatus(t, other.request(t, http.MethodPost, "/api/v1/auth/password/change", map[string]string{
		"new_password": "senha-definitiva",
	}), http.StatusNoContent)
	assertScheduleError(t, other.request(t, http.MethodPost, path, input), http.StatusNotFound, "appointment_not_found")
	withoutCSRF := operationalBookingRequest(t, t.Context(), fixture.publicBookingFixture, map[string]any{"version": "0"})
	withoutCSRF.URL.Path = path
	withoutCSRF.Header.Del("X-CSRF-Token")
	response, err := fixture.owner.client.Do(withoutCSRF)
	if err != nil {
		t.Fatal(err)
	}
	assertScheduleError(t, response, http.StatusForbidden, "csrf_failed")
	assertStatus(t, professional.request(t, http.MethodPost, path, map[string]string{"version": "0", "reason": "extra"}), http.StatusBadRequest)
	first := readAgendaStateUpdate(t, professional.request(t, http.MethodPost, path, input))
	retry := readAgendaStateUpdate(t, professional.request(t, http.MethodPost, path, input))
	if first != retry || first.Appointment.State != "no_show" || first.Appointment.Version != "1" ||
		!first.Appointment.StartsAt.Equal(start) || first.Terms.PriceCents != 1000 || first.Terms.DurationMinutes != 30 {
		t.Fatalf("unexpected no-show or replay: %+v / %+v", first, retry)
	}
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, input), http.StatusConflict, "appointment_changed")
	var actor string
	var at time.Time
	var reason *string
	err = integrationPool.QueryRow(t.Context(), `SELECT changed_by::text, changed_at, reason
		FROM appointment_state_changes WHERE appointment_id = $1 AND previous_state = 'scheduled' AND new_state = 'no_show'`,
		fixture.appointmentID).Scan(&actor, &at, &reason)
	if err != nil || actor != fixture.pair.professionalID || !at.Equal(start) || reason != nil {
		t.Fatalf("unexpected no-show audit: %q %s %v err=%v", actor, at, reason, err)
	}
	assertBlockImpactAppointment(t, fixture.appointmentID, "no_show", 1)
}

func TestOperationalNoShowAndCancellationCompeteForOneTransition(t *testing.T) {
	fixture := newPublicCancellationFixture(t)
	fixture.clock.Store(fixture.now.Add(time.Hour).Unix())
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
	absence := operationalBookingRequest(t, ctx, fixture.publicBookingFixture, map[string]any{"version": "0"})
	absence.URL.Path += "/" + fixture.appointmentID.String() + "/no-show"
	cancellation := operationalBookingRequest(t, ctx, fixture.publicBookingFixture, map[string]any{"version": "0", "reason": "Solicitação registrada"})
	cancellation.URL.Path = operationalCancellationPath(fixture.appointmentID)
	// Probe the route first so an absent implementation fails without waiting on the locks.
	assertStatus(t, fixture.owner.request(t, http.MethodPost, absence.URL.Path, map[string]string{"version": "invalid"}), http.StatusBadRequest)
	first := startScheduleRequest(fixture.owner.client, absence)
	second := startScheduleRequest(fixture.owner.client, cancellation)
	waitForBlockedDatabaseQueryCount(t, ctx, "LockProfessionalUser", 2)
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	noShow, canceled := finishScheduleRequest(t, ctx, first), finishScheduleRequest(t, ctx, second)
	if noShow.StatusCode == http.StatusOK {
		readAgendaStateUpdate(t, noShow)
		assertScheduleError(t, canceled, http.StatusConflict, "appointment_changed")
		assertBlockImpactAppointment(t, fixture.appointmentID, "no_show", 1)
	} else {
		readAgendaStateUpdate(t, canceled)
		assertScheduleError(t, noShow, http.StatusConflict, "appointment_changed")
		assertBlockImpactAppointment(t, fixture.appointmentID, "canceled", 1)
	}
}
