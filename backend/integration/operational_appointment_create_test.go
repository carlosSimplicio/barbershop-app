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

type operationalBookingConfirmation struct {
	TimeZone    string                           `json:"time_zone"`
	Terms       api.PublicAppointmentTerms       `json:"terms"`
	Appointment api.OperationalAgendaAppointment `json:"appointment"`
}

const operationalBookingPath = "/api/v1/appointments"

func TestOperationalAppointmentCreationChecksAccessRevalidatesTermsAndReplays(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	owner := fixture.owner
	runLookupSQL(t, "UPDATE establishments SET logo_id = NULL WHERE id = $1", fixture.pair.establishmentID)
	assertStatus(t, owner.request(t, http.MethodPatch, "/api/v1/establishment/settings", map[string]int{
		"minimum_booking_notice_minutes": 60,
	}), http.StatusNoContent)
	assertStatus(t, owner.request(t, http.MethodPatch, "/api/v1/services/"+fixture.pair.serviceID,
		map[string]int{"price_cents": 1800, "duration_minutes": 45}), http.StatusOK)

	response := owner.request(t, http.MethodPost, operationalBookingPath, fixture.input)
	assertStatus(t, response, http.StatusConflict)
	var conflict api.PublicAppointmentConflictResponse
	decodeJSON(t, response, &conflict)
	if conflict.Code != "terms_changed" || conflict.CurrentTerms == nil ||
		conflict.CurrentTerms.PriceCents != 1800 || conflict.CurrentTerms.DurationMinutes != 45 ||
		conflict.SlotAvailable == nil || !*conflict.SlotAvailable {
		t.Fatalf("unexpected updated terms: %+v", conflict)
	}
	fixture.assertPersisted(t, 0, 0, false)

	runLookupSQL(t, "INSERT INTO clients (establishment_id, name, normalized_phone) VALUES ($1, 'Nome cadastrado', '+551100000000')", fixture.pair.establishmentID)
	input := maps.Clone(fixture.input)
	input["operation_key"], input["expected_price_cents"], input["expected_duration_minutes"] = uuid.NewString(), 1800, 45
	withoutCSRF := fixture.start(t, t.Context(), input)
	withoutCSRF.URL.Path = operationalBookingPath
	response, err := owner.client.Do(withoutCSRF)
	if err != nil {
		t.Fatal(err)
	}
	assertScheduleError(t, response, http.StatusForbidden, "csrf_failed")
	anonymous := fixture.start(t, t.Context(), input)
	anonymous.URL.Path = operationalBookingPath
	response, err = fixture.anonymous.client.Do(anonymous)
	if err != nil {
		t.Fatal(err)
	}
	assertScheduleError(t, response, http.StatusForbidden, "csrf_failed")

	professional := independentClient(t, owner)
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email": "pro@" + fixture.pair.slug + ".example.test", "password": "senha-temporaria",
	}), http.StatusOK)
	assertScheduleError(t, professional.request(t, http.MethodPost, operationalBookingPath, input), http.StatusForbidden, "password_change_required")
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/password/change", map[string]string{"new_password": "senha-definitiva"}), http.StatusNoContent)
	other := createServicesProfessional(t, owner, "Outro profissional", "agendamento-interno@example.test")
	foreign := maps.Clone(input)
	foreign["professional_id"] = other
	assertScheduleError(t, professional.request(t, http.MethodPost, operationalBookingPath, foreign), http.StatusForbidden, "forbidden")

	first := decodeOperationalAppointment(t, professional.request(t, http.MethodPost, operationalBookingPath, input))
	if first.Appointment.ClientName != "Nome cadastrado" || first.Appointment.ProfessionalId.String() != fixture.pair.professionalID ||
		first.Appointment.State != "scheduled" || first.Appointment.Version != "0" ||
		!first.Appointment.StartsAt.Equal(fixture.now.Add(15*time.Minute)) || !first.Appointment.EndsAt.Equal(fixture.now.Add(time.Hour)) ||
		first.TimeZone != saoPauloScheduleZone || first.Terms.PriceCents != 1800 || first.Appointment.PriceCents != 1800 || first.Appointment.Completion != nil || first.Terms.DurationMinutes != 45 {
		t.Fatalf("unexpected internal booking: %+v", first)
	}
	replay := decodeOperationalAppointment(t, professional.request(t, http.MethodPost, operationalBookingPath, input))
	if first != replay {
		t.Fatalf("a repeated internal request returned a different booking: %+v", replay)
	}
	assertScheduleError(t, owner.request(t, http.MethodPost, operationalBookingPath, input), http.StatusConflict, "operation_conflict")
	runLookupSQL(t, "UPDATE appointments SET professional_id = $2 WHERE id = $1", first.Appointment.Id, other)
	assertScheduleError(t, professional.request(t, http.MethodPost, operationalBookingPath, input), http.StatusNotFound, "appointment_not_found")
	fixture.assertPersisted(t, 1, 1, true)
	expireAvailabilityTrialAt(t, fixture.pair, time.Now().Add(-time.Minute))
	assertScheduleError(t, professional.request(t, http.MethodPost, operationalBookingPath, input), http.StatusForbidden, "read_only")
}

func TestOperationalAppointmentCompetesAtomicallyWithPublicBooking(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	internalInput := maps.Clone(fixture.input)
	internalInput["operation_key"] = uuid.NewString()
	internalInput["phone"] = "(11) 0000-0002"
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
	internalRequest := startScheduleRequest(fixture.owner.client, operationalBookingRequest(t, ctx, fixture, internalInput))
	publicRequest := startScheduleRequest(fixture.anonymous.client, fixture.start(t, ctx, fixture.input))
	waitForBlockedDatabaseQueryCount(t, ctx, "LockProfessionalUser", 2)
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	internal, public := finishScheduleRequest(t, ctx, internalRequest), finishScheduleRequest(t, ctx, publicRequest)
	if internal.StatusCode == http.StatusCreated {
		decodeOperationalAppointment(t, internal)
		assertScheduleError(t, public, http.StatusConflict, "slot_unavailable")
	} else {
		decodePublicAppointment(t, public)
		assertScheduleError(t, internal, http.StatusConflict, "slot_unavailable")
	}
	fixture.assertPersisted(t, 1, 1, true)
}

func TestOperationalAppointmentObservesABlockCommittedWhileWaiting(t *testing.T) {
	fixture := newPublicBookingFixture(t)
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
	request := startScheduleRequest(fixture.owner.client, operationalBookingRequest(t, ctx, fixture, fixture.input))
	waitForBlockedDatabaseQuery(t, ctx, "LockProfessionalUser")
	seedAvailabilityBlock(t, ctx, gate, fixture.pair, fixture.now.Add(20*time.Minute), fixture.now.Add(40*time.Minute), false)
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	assertScheduleError(t, finishScheduleRequest(t, ctx, request), http.StatusConflict, "slot_unavailable")
	fixture.assertPersisted(t, 0, 0, false)
}

func TestOperationalAppointmentRejectsAnInFlightProfessionalAfterCredentialChange(t *testing.T) {
	for _, scenario := range []struct {
		name    string
		replay  bool
		active  bool
		records int
	}{
		{name: "replay after deactivation", replay: true, records: 1},
		{name: "creation after temporary password reset", active: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture := newPublicBookingFixture(t)
			professional := independentClient(t, fixture.owner)
			assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{
				"email": "pro@" + fixture.pair.slug + ".example.test", "password": "senha-temporaria",
			}), http.StatusOK)
			assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/password/change", map[string]string{"new_password": "senha-definitiva"}), http.StatusNoContent)
			if scenario.replay {
				decodeOperationalAppointment(t, professional.request(t, http.MethodPost, operationalBookingPath, fixture.input))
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
			request := fixture.start(t, ctx, fixture.input)
			request.URL.Path = operationalBookingPath
			request.Header.Set("X-CSRF-Token", professional.cookie(t, csrfCookieName).Value)
			pending := startScheduleRequest(professional.client, request)
			waitForBlockedDatabaseQuery(t, ctx, "LockProfessionalUser")
			if _, err := gate.Exec(ctx, "UPDATE users SET active = $2, credential_version = credential_version + 1, password_change_required = $2 WHERE id = $1", fixture.pair.professionalID, scenario.active); err != nil {
				t.Fatal(err)
			}
			if _, err := gate.Exec(ctx, "UPDATE auth_sessions SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL", fixture.pair.professionalID); err != nil {
				t.Fatal(err)
			}
			if err := gate.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			assertScheduleError(t, finishScheduleRequest(t, ctx, pending), http.StatusUnauthorized, "authentication_required")
			fixture.assertPersisted(t, scenario.records, scenario.records, scenario.records > 0)
		})
	}
}

func TestOperationalAppointmentRejectsAnInFlightOwnerAfterCredentialChange(t *testing.T) {
	fixture := newPublicBookingFixture(t)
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
	pending := startScheduleRequest(fixture.owner.client, operationalBookingRequest(t, ctx, fixture, fixture.input))
	waitForBlockedDatabaseQuery(t, ctx, "LockProfessionalUser")
	revokeAgendaOwner(t, ctx, gate, fixture.pair.establishmentID)
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	assertScheduleError(t, finishScheduleRequest(t, ctx, pending), http.StatusUnauthorized, "authentication_required")
	fixture.assertPersisted(t, 0, 0, false)
}

func revokeAgendaOwner(t *testing.T, ctx context.Context, tx availabilityFixtureExecutor, tenant string) {
	t.Helper()
	if _, err := tx.Exec(ctx, "UPDATE users SET credential_version = credential_version + 1 WHERE establishment_id = $1 AND role = 'owner'", tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE auth_sessions AS session SET revoked_at = now()
		FROM users AS account WHERE session.user_id = account.id AND account.establishment_id = $1
		  AND account.role = 'owner' AND session.revoked_at IS NULL`, tenant); err != nil {
		t.Fatal(err)
	}
}

func operationalBookingRequest(t *testing.T, ctx context.Context, fixture publicBookingFixture, input map[string]any) *http.Request {
	t.Helper()
	request := fixture.start(t, ctx, input)
	request.URL.Path = operationalBookingPath
	request.Header.Set("X-CSRF-Token", fixture.owner.cookie(t, csrfCookieName).Value)
	return request
}

func decodeOperationalAppointment(t *testing.T, response *http.Response) operationalBookingConfirmation {
	t.Helper()
	assertStatus(t, response, http.StatusCreated)
	assertAvailabilityNoStore(t, response)
	var confirmation operationalBookingConfirmation
	decodeJSON(t, response, &confirmation)
	if confirmation.Appointment.Id == uuid.Nil {
		t.Fatal("expected the confirmed appointment identifier")
	}
	return confirmation
}
