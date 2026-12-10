//go:build integration

package integration_test

import (
	"context"
	"maps"
	"net/http"
	"reflect"
	"testing"
	"time"

	api "barbershop-app/backend/openapi/generated"

	"github.com/google/uuid"
)

func TestOperationalReschedulingKeepsTheReservationAndRecordsStaffRevisions(t *testing.T) {
	fixture := newPublicReschedulingFixture(t)
	other := createServicesProfessional(t, fixture.owner, "Outra profissional", "agenda-reagendamento@example.test")
	saveSchedule(t, fixture.owner, other, []api.ProfessionalWorkPeriod{{Weekday: 1, StartTime: "09:00", EndTime: "11:30"}})
	newService := createAgendaOptionsService(t, fixture.owner, "Barba")
	setProfessionalPair(t, fixture.owner, fixture.pair.professionalID, newService, true)
	setProfessionalPair(t, fixture.owner, other, newService, true)
	setProfessionalPair(t, fixture.owner, other, fixture.pair.serviceID, true)
	professional := independentClient(t, fixture.owner)
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email": "pro@" + fixture.pair.slug + ".example.test", "password": "senha-temporaria",
	}), http.StatusOK)
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/password/change", map[string]string{"new_password": "senha-definitiva"}), http.StatusNoContent)

	// The original appointment has already started when the team moves it.
	fixture.clock.Store(fixture.now.Add(30 * time.Minute).Unix())
	path := operationalReschedulePath(fixture.appointmentID)
	firstStart := fixture.now.Add(75 * time.Minute)
	input := operationalRescheduleInput(fixture, firstStart, "0")
	forbidden := maps.Clone(input)
	forbidden["professional_id"], forbidden["service_id"] = other, newService
	assertScheduleError(t, professional.request(t, http.MethodPost, path, forbidden), http.StatusForbidden, "forbidden")
	input["service_id"] = newService
	response := professional.request(t, http.MethodPost, path, input)
	assertStatus(t, response, http.StatusConflict)
	var changed api.PublicAppointmentConflictResponse
	decodeJSON(t, response, &changed)
	if changed.Code != "terms_changed" || changed.CurrentTerms == nil || changed.CurrentTerms.PriceCents != 2500 || changed.CurrentTerms.DurationMinutes != 45 {
		t.Fatalf("unexpected terms conflict: %+v", changed)
	}
	var startsAt time.Time
	if err := integrationPool.QueryRow(t.Context(), "SELECT starts_at FROM appointments WHERE id = $1", fixture.appointmentID).Scan(&startsAt); err != nil || !startsAt.Equal(fixture.now.Add(15*time.Minute)) {
		t.Fatalf("terms conflict changed the reservation: starts_at=%s err=%v", startsAt, err)
	}
	input["expected_price_cents"], input["expected_duration_minutes"] = 2500, 45
	first := readOperationalReschedule(t, professional.request(t, http.MethodPost, path, input))
	replay := readOperationalReschedule(t, professional.request(t, http.MethodPost, path, input))
	if first != replay || first.Appointment.Id.String() != fixture.appointmentID || first.Appointment.Version != "1" ||
		first.Appointment.ProfessionalId.String() != fixture.pair.professionalID || first.Appointment.ServiceId.String() != newService ||
		!first.Appointment.StartsAt.Equal(firstStart) || !first.Appointment.EndsAt.Equal(firstStart.Add(45*time.Minute)) {
		t.Fatalf("unexpected first revision or replay: %+v / %+v", first, replay)
	}
	stale := maps.Clone(input)
	stale["operation_key"] = uuid.NewString()
	assertScheduleError(t, professional.request(t, http.MethodPost, path, stale), http.StatusConflict, "appointment_changed")

	assertStatus(t, fixture.owner.request(t, http.MethodPatch, "/api/v1/services/"+newService,
		map[string]int{"price_cents": 3300, "duration_minutes": 60}), http.StatusOK)
	otherPair := fixture.pair
	otherPair.professionalID = other
	secondStart := fixture.now.Add(90 * time.Minute)
	seedAvailabilityBlock(t, t.Context(), integrationPool, otherPair, firstStart, secondStart, false)
	transfer := operationalRescheduleInput(fixture, firstStart, "1")
	transfer["professional_id"], transfer["service_id"] = other, newService
	transfer["expected_price_cents"], transfer["expected_duration_minutes"] = 2500, 45
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, transfer), http.StatusConflict, "slot_unavailable")
	transfer["starts_at"] = secondStart.Format(time.RFC3339)
	moved := readOperationalReschedule(t, fixture.owner.request(t, http.MethodPost, path, transfer))
	if moved.Appointment.ProfessionalId.String() != other || moved.Appointment.Version != "2" || moved.Terms.PriceCents != 2500 ||
		moved.Terms.DurationMinutes != 45 || !moved.Appointment.StartsAt.Equal(secondStart) ||
		!moved.Appointment.EndsAt.Equal(secondStart.Add(45*time.Minute)) {
		t.Fatalf("transfer changed the terms of the same service: %+v", moved)
	}
	assertScheduleError(t, professional.request(t, http.MethodPost, path, input), http.StatusNotFound, "appointment_not_found")

	thirdStart := fixture.now.Add(105 * time.Minute)
	ownerChangesService := operationalRescheduleInput(fixture, thirdStart, "2")
	ownerChangesService["professional_id"] = other
	third := readOperationalReschedule(t, fixture.owner.request(t, http.MethodPost, path, ownerChangesService))
	if third.Appointment.Version != "3" || third.Appointment.ServiceId.String() != fixture.pair.serviceID ||
		third.Terms.PriceCents != 1000 || third.Terms.DurationMinutes != 30 || !third.Appointment.StartsAt.Equal(thirdStart) {
		t.Fatalf("owner could not change the service: %+v", third)
	}
	rows, err := integrationPool.Query(t.Context(), `SELECT users.role, previous_price_cents, new_price_cents
		FROM appointment_reschedule_revisions AS revisions JOIN users
		  ON (users.id, users.establishment_id) = (revisions.changed_by, revisions.establishment_id)
		WHERE revisions.appointment_id = $1 ORDER BY revisions.new_version`, fixture.appointmentID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type revision struct {
		role          string
		before, after int
	}
	var history []revision
	for rows.Next() {
		var item revision
		if err := rows.Scan(&item.role, &item.before, &item.after); err != nil {
			t.Fatal(err)
		}
		history = append(history, item)
	}
	if err := rows.Err(); err != nil || !reflect.DeepEqual(history, []revision{
		{"professional", 1000, 2500}, {"owner", 2500, 2500}, {"owner", 2500, 1000},
	}) {
		t.Fatalf("unexpected staff history: %+v, error=%v", history, err)
	}
	fixture.assertPersisted(t, 1, 1, true)
}

func TestOperationalAndPublicReschedulingPermitOneRevisionOfTheSameVersion(t *testing.T) {
	fixture := newPublicReschedulingFixture(t)
	publicInput := fixture.confirmationInput(t, fixture.now.Add(time.Hour))
	staffInput := operationalRescheduleInput(fixture, fixture.now.Add(90*time.Minute), "0")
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
	staffRequest := operationalBookingRequest(t, ctx, fixture.publicBookingFixture, staffInput)
	staffRequest.URL.Path = operationalReschedulePath(fixture.appointmentID)
	staffResult := startScheduleRequest(fixture.owner.client, staffRequest)
	publicResult := startScheduleRequest(fixture.anonymous.client, fixture.startRescheduling(t, ctx, publicInput))
	waitForBlockedDatabaseQueryCount(t, ctx, "LockProfessionalUser", 2)
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	staff, public := finishScheduleRequest(t, ctx, staffResult), finishScheduleRequest(t, ctx, publicResult)
	staffWon := staff.StatusCode == http.StatusOK
	if staffWon {
		readOperationalReschedule(t, staff)
		assertScheduleError(t, public, http.StatusConflict, "appointment_changed")
	} else {
		assertStatus(t, public, http.StatusOK)
		assertScheduleError(t, staff, http.StatusConflict, "appointment_changed")
	}
	var count, staffCount int
	err = integrationPool.QueryRow(t.Context(), `SELECT count(*), count(changed_by)
		FROM appointment_reschedule_revisions WHERE appointment_id = $1 AND new_version = 1`, fixture.appointmentID).Scan(&count, &staffCount)
	if err != nil || count != 1 || (staffCount == 1) != staffWon {
		t.Fatalf("history did not preserve exactly one revision with the right actor: count=%d staff=%d err=%v", count, staffCount, err)
	}
}

func TestOperationalReschedulingRejectsOwnerCredentialsChangedWhileWaiting(t *testing.T) {
	for _, repeat := range []bool{false, true} {
		name := "new revision"
		if repeat {
			name = "replay"
		}
		t.Run(name, func(t *testing.T) {
			fixture := newPublicReschedulingFixture(t)
			nextStart := fixture.now.Add(time.Hour)
			input := operationalRescheduleInput(fixture, nextStart, "0")
			wantRevisions, wantStart := 0, fixture.now.Add(15*time.Minute)
			if repeat {
				readOperationalReschedule(t, fixture.owner.request(t, http.MethodPost, operationalReschedulePath(fixture.appointmentID), input))
				wantRevisions, wantStart = 1, nextStart
			}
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
			request := operationalBookingRequest(t, ctx, fixture.publicBookingFixture, input)
			request.URL.Path = operationalReschedulePath(fixture.appointmentID)
			pending := startScheduleRequest(fixture.owner.client, request)
			waitForBlockedDatabaseQuery(t, ctx, "LockProfessionalUser")
			revokeAgendaOwner(t, ctx, gate, fixture.pair.establishmentID)
			if err := gate.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			assertScheduleError(t, finishScheduleRequest(t, ctx, pending), http.StatusUnauthorized, "authentication_required")
			var revisions int
			var startsAt time.Time
			err = integrationPool.QueryRow(t.Context(), `SELECT starts_at,
			   (SELECT count(*) FROM appointment_reschedule_revisions AS h WHERE h.appointment_id = a.id)
			   FROM appointments AS a WHERE a.id = $1`, fixture.appointmentID).Scan(&startsAt, &revisions)
			if err != nil || revisions != wantRevisions || !startsAt.Equal(wantStart) {
				t.Fatalf("owner with revoked credentials changed the reservation: start=%s revisions=%d err=%v", startsAt, revisions, err)
			}
		})
	}
}

func operationalRescheduleInput(fixture publicReschedulingFixture, start time.Time, version string) map[string]any {
	input := maps.Clone(fixture.input)
	delete(input, "name")
	delete(input, "phone")
	input["starts_at"], input["version"], input["operation_key"] = start.UTC().Format(time.RFC3339), version, uuid.NewString()
	return input
}

func operationalReschedulePath(id string) string {
	return operationalBookingPath + "/" + id + "/reschedule"
}

func readOperationalReschedule(t *testing.T, response *http.Response) operationalBookingConfirmation {
	t.Helper()
	assertStatus(t, response, http.StatusOK)
	assertAvailabilityNoStore(t, response)
	var confirmed operationalBookingConfirmation
	decodeJSON(t, response, &confirmed)
	return confirmed
}
