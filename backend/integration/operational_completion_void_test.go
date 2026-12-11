//go:build integration

package integration_test

import (
	"context"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
)

func completionVoidPath(id uuid.UUID) string {
	return operationalBookingPath + "/" + id.String() + "/completion-void"
}

func completionVoidInput(version string) map[string]any {
	return map[string]any{"version": version, "reason": " Lançado por engano "}
}

func assertCurrentRecordCount(t *testing.T, appointment uuid.UUID, expected int) {
	t.Helper()
	var count int
	err := integrationPool.QueryRow(t.Context(), "SELECT count(*) FROM service_records WHERE appointment_id = $1 AND voided_at IS NULL", appointment).Scan(&count)
	if err != nil || count != expected {
		t.Fatalf("current records = %d, want %d, err=%v", count, expected, err)
	}
}

func TestCompletionVoidPreservesTheRecordAndTheState(t *testing.T) {
	fixture, completedAt := newCompletedFixture(t, commissionBody("percentage", "rate_basis_points", 1000))
	path := completionVoidPath(fixture.appointmentID)
	professional := agendaProfessional(t, fixture.owner, "pro@"+fixture.pair.slug+".example.test")
	voidedAt := completedAt.Add(time.Hour)
	fixture.clock.Store(voidedAt.Unix())

	assertScheduleError(t, professional.request(t, http.MethodPost, path, completionVoidInput("1")), http.StatusForbidden, "forbidden")
	foreign := independentClient(t, fixture.owner)
	registration := defaultOwnerRegistration()
	registration.Slug, registration.Email = "anulacao-vizinha", "anulacao-vizinha@example.test"
	registerAndConfirmOwner(t, foreign, registration)
	includeAvailabilityTrialTime(t, availabilityPair{establishmentID: authenticatedEstablishmentID(t, foreign)}, voidedAt)
	assertScheduleError(t, foreign.request(t, http.MethodPost, path, completionVoidInput("1")), http.StatusNotFound, "appointment_not_found")
	withoutCSRF := operationalBookingRequest(t, t.Context(), fixture.publicBookingFixture, completionVoidInput("1"))
	withoutCSRF.URL.Path = path
	withoutCSRF.Header.Del("X-CSRF-Token")
	response, err := fixture.owner.client.Do(withoutCSRF)
	if err != nil {
		t.Fatal(err)
	}
	assertScheduleError(t, response, http.StatusForbidden, "csrf_failed")
	for _, invalid := range []map[string]any{
		{"version": "1"}, {"version": "1", "reason": " "}, {"reason": "Motivo"}, {"version": "1", "reason": "Motivo", "charged_amount_cents": 0},
	} {
		assertStatus(t, fixture.owner.request(t, http.MethodPost, path, invalid), http.StatusBadRequest)
	}
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, completionVoidInput("0")), http.StatusConflict, "appointment_changed")
	assertCurrentRecordCount(t, fixture.appointmentID, 1)

	voided := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, completionVoidInput("1")))
	assertCompletion(t, voided, 1000, 100, "pix", completedAt)
	if at := voided.Appointment.Completion.VoidedAt; at == nil || !at.Equal(voidedAt) || voided.Appointment.Version != "2" {
		t.Fatalf("unexpected void: %+v", voided)
	}
	fixture.clock.Store(voidedAt.Add(time.Hour).Unix())
	if replay := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, completionVoidInput("1"))); !reflect.DeepEqual(voided, replay) {
		t.Fatalf("unexpected replay: %+v", replay)
	}
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, map[string]any{"version": "1", "reason": "Outro motivo"}), http.StatusConflict, "appointment_changed")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, completionVoidInput("2")), http.StatusConflict, "appointment_changed")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, completionCorrectionPath(fixture.appointmentID), completionCorrectionInput("2", 500, "pix")),
		http.StatusConflict, "appointment_changed")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, completionPath(fixture.appointmentID), completionInput("0", "pix")),
		http.StatusConflict, "appointment_changed")
	assertServiceRecordCount(t, fixture.appointmentID, 1)
	assertCurrentRecordCount(t, fixture.appointmentID, 0)
	assertAppointmentVersion(t, fixture.appointmentID, "completed", 2)

	// Voids recorded by the previous backend remain recoverable.
	runLookupSQL(t, "UPDATE service_records SET voided_schedule_version = NULL WHERE appointment_id = $1", fixture.appointmentID)
	if replay := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, completionVoidInput("1"))); !reflect.DeepEqual(voided, replay) {
		t.Fatalf("unexpected legacy replay: %+v", replay)
	}
}

func TestCompletionVoidUsesTheCurrentVersionWhenTheClockMovesBackward(t *testing.T) {
	fixture, completedAt := newCompletedFixture(t, commissionBody("percentage", "rate_basis_points", 1000))
	voidPath := completionVoidPath(fixture.appointmentID)
	statePath := operationalCorrectionPath(fixture.appointmentID)
	fixture.clock.Store(completedAt.Add(time.Second).Unix())
	readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, voidPath, completionVoidInput("1")))
	readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, statePath, correctionInput("2", "no_show")))

	newCompletedAt := completedAt.Add(-2 * time.Second)
	fixture.clock.Store(newCompletedAt.Unix())
	readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, statePath, map[string]any{
		"version": "3", "target_state": "completed", "reason": "Cliente compareceu", "charged_amount_cents": 600, "payment_method": "cash",
	}))
	newVoidedAt := newCompletedAt.Add(time.Second)
	fixture.clock.Store(newVoidedAt.Unix())
	input := map[string]any{"version": "4", "reason": "Segundo lançamento incorreto"}
	voided := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, voidPath, input))
	assertCompletion(t, voided, 600, 60, "cash", newCompletedAt)
	if at := voided.Appointment.Completion.VoidedAt; at == nil || !at.Equal(newVoidedAt) || voided.Appointment.Version != "5" {
		t.Fatalf("unexpected void: %+v", voided)
	}
	replay := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, voidPath, input))
	if !reflect.DeepEqual(voided, replay) {
		t.Fatalf("unexpected replay: %+v", replay)
	}
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, voidPath, completionVoidInput("4")), http.StatusConflict, "appointment_changed")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, voidPath, completionVoidInput("1")), http.StatusConflict, "appointment_changed")
	assertCurrentRecordCount(t, fixture.appointmentID, 0)
	assertServiceRecordCount(t, fixture.appointmentID, 2)
}

func TestAgendaListsTheCurrentRecordAheadOfVoidedOnes(t *testing.T) {
	fixture, completedAt := newCompletedFixture(t, commissionBody("percentage", "rate_basis_points", 1000))
	// Seed an older and a newer void around the current record.
	for _, record := range []struct {
		charged int
		at      time.Time
	}{{700, completedAt.Add(-time.Minute)}, {800, completedAt.Add(time.Minute)}} {
		runLookupSQL(t, `INSERT INTO service_records (establishment_id, appointment_id, professional_id, service_id, charged_amount_cents, payment_method,
			commission_rate_basis_points, commission_amount_cents, occurred_at, completed_at, completed_by, voided_at, voided_by, void_reason)
			VALUES ($1, $2, $3, $4, $5, 'cash', 0, 0, $6, $6, $3, $6, $3, 'Motivo')`,
			fixture.pair.establishmentID, fixture.appointmentID, fixture.pair.professionalID, fixture.pair.serviceID, record.charged, record.at)
	}
	professional := agendaProfessional(t, fixture.owner, "pro@"+fixture.pair.slug+".example.test")
	type page struct {
		HasMore      bool `json:"has_more"`
		Appointments []struct {
			Completion map[string]any `json:"completion"`
		} `json:"appointments"`
	}
	location, err := time.LoadLocation(saoPauloScheduleZone)
	if err != nil {
		t.Fatal(err)
	}
	path := operationalBookingPath + "?limit=1&date=" + fixture.now.In(location).Format(time.DateOnly)
	assertListed := func(charged float64, voided bool) {
		t.Helper()
		for _, client := range []*testApplication{fixture.owner, professional} {
			response := client.request(t, http.MethodGet, path, nil)
			assertStatus(t, response, http.StatusOK)
			var listed page
			decodeJSON(t, response, &listed)
			if len(listed.Appointments) != 1 || listed.HasMore {
				t.Fatalf("records duplicated the appointment: %+v", listed)
			}
			_, hasVoid := listed.Appointments[0].Completion["voided_at"]
			if listed.Appointments[0].Completion["charged_amount_cents"] != charged || hasVoid != voided {
				t.Fatalf("unexpected completion: %+v", listed)
			}
		}
	}
	assertListed(1000, false)
	readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, completionVoidPath(fixture.appointmentID), completionVoidInput("1")))
	expireAvailabilityTrialAt(t, fixture.pair, time.Now().Add(-time.Minute))
	assertListed(1000, true)
	runLookupSQL(t, "UPDATE service_records SET voided_schedule_version = NULL WHERE appointment_id = $1", fixture.appointmentID)
	// When only legacy voids exist, the latest completion is shown.
	assertListed(800, true)
	runLookupSQL(t, "UPDATE appointments SET state = 'canceled' WHERE id = $1", fixture.appointmentID)
	response := fixture.owner.request(t, http.MethodGet, path, nil)
	assertStatus(t, response, http.StatusOK)
	var listed page
	decodeJSON(t, response, &listed)
	if len(listed.Appointments) != 1 || listed.Appointments[0].Completion != nil {
		t.Fatalf("a canceled appointment exposed its voided record: %+v", listed)
	}
}

func TestCompletionVoidAndCorrectionCompeteForTheSameVersion(t *testing.T) {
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
	void := operationalBookingRequest(t, ctx, fixture.publicBookingFixture, completionVoidInput("1"))
	void.URL.Path = completionVoidPath(fixture.appointmentID)
	correction := operationalBookingRequest(t, ctx, fixture.publicBookingFixture, completionCorrectionInput("1", 500, "cash"))
	correction.URL.Path = completionCorrectionPath(fixture.appointmentID)
	first, second := startScheduleRequest(fixture.owner.client, void), startScheduleRequest(fixture.owner.client, correction)
	waitForBlockedDatabaseQueryCount(t, ctx, "LockProfessionalUser", 2)
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	voided, corrected := finishScheduleRequest(t, ctx, first), finishScheduleRequest(t, ctx, second)
	if voided.StatusCode == http.StatusOK {
		readAgendaStateUpdate(t, voided)
		assertScheduleError(t, corrected, http.StatusConflict, "appointment_changed")
		assertCurrentRecordCount(t, fixture.appointmentID, 0)
		assertCorrectionCount(t, fixture.appointmentID, 0)
	} else {
		readAgendaStateUpdate(t, corrected)
		assertScheduleError(t, voided, http.StatusConflict, "appointment_changed")
		assertCurrentRecordCount(t, fixture.appointmentID, 1)
		assertCorrectionCount(t, fixture.appointmentID, 1)
	}
	assertAppointmentVersion(t, fixture.appointmentID, "completed", 2)
}
