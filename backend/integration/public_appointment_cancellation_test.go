//go:build integration

package integration_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	api "barbershop-app/backend/openapi/generated"
	"github.com/google/uuid"
)

type publicCancellationFixture struct {
	publicBookingFixture
	appointmentID uuid.UUID
}

func newPublicCancellationFixture(t *testing.T) publicCancellationFixture {
	t.Helper()
	booking := newPublicBookingFixture(t)
	confirmed := decodePublicAppointment(t, booking.post(t, booking.input))
	return publicCancellationFixture{publicBookingFixture: booking, appointmentID: uuid.MustParse(confirmed["id"].(string))}
}

func (fixture publicCancellationFixture) cancel(t *testing.T) *http.Response {
	t.Helper()
	return fixture.anonymous.request(t, http.MethodPost, fixture.path+"/cancel", fixture.body())
}

func (fixture publicCancellationFixture) body() map[string]any {
	return map[string]any{"appointment_id": fixture.appointmentID, "phone": fixture.input["phone"], "version": "0"}
}

func (fixture publicCancellationFixture) startCancel(t *testing.T, ctx context.Context) *http.Request {
	t.Helper()
	booking := fixture.publicBookingFixture
	booking.path += "/cancel"
	return booking.start(t, ctx, fixture.body())
}

func TestPublicAppointmentCancellationPreservesHistoryReleasesSlotAndReplays(t *testing.T) {
	fixture := newPublicCancellationFixture(t)
	start := fixture.now.Add(15 * time.Minute)
	runLookupSQL(t, "UPDATE establishments SET customer_change_deadline_minutes = 15 WHERE id = $1", fixture.pair.establishmentID)
	lookup := func() api.PublicAppointmentLookupResponse {
		return readLookupPage(t, fixture.anonymous.request(t, http.MethodPost, lookupPath(fixture.pair.slug), lookupBody("+551100000000", "")))
	}
	assertLookupIDs(t, lookup().Appointments, []uuid.UUID{fixture.appointmentID})
	availabilityPath := fixture.pair.path(fixture.now.Format(time.DateOnly))
	containsSlot := func() bool {
		day := readPublicAvailability(t, fixture.anonymous.request(t, http.MethodGet, availabilityPath, nil))
		for _, slot := range day.Slots {
			if slot.Start == start.Format(time.RFC3339) {
				return true
			}
		}
		return false
	}
	if containsSlot() {
		t.Fatal("scheduled appointment did not hold its time")
	}
	response := fixture.cancel(t)
	assertStatus(t, response, http.StatusNoContent)
	assertAvailabilityNoStore(t, response)
	assertLookupIDs(t, lookup().Appointments, nil)
	if !containsSlot() {
		t.Fatal("canceled appointment did not release its time")
	}
	fixture.clock.Store(start.Add(time.Minute).Unix())
	assertStatus(t, fixture.cancel(t), http.StatusNoContent)

	var state string
	var startsAt, endsAt, changedAt time.Time
	var price, duration int
	var matchesClient bool
	err := integrationPool.QueryRow(t.Context(), `SELECT a.state, a.starts_at, a.ends_at, a.price_cents, a.duration_minutes,
		h.changed_at, h.client_id = a.client_id
		FROM appointments a JOIN appointment_state_changes h ON (h.appointment_id, h.establishment_id) = (a.id, a.establishment_id)
		WHERE a.id = $1 AND h.previous_state = 'scheduled' AND h.new_state = 'canceled'
		AND h.changed_by IS NULL AND h.block_id IS NULL AND h.reason IS NULL`, fixture.appointmentID).
		Scan(&state, &startsAt, &endsAt, &price, &duration, &changedAt, &matchesClient)
	if err != nil || state != "canceled" || !startsAt.Equal(start) || !endsAt.Equal(start.Add(30*time.Minute)) || price != 1000 || duration != 30 || !changedAt.Equal(fixture.now) || !matchesClient {
		t.Fatalf("unexpected cancellation audit or changed appointment terms: %v", err)
	}
	assertBlockImpactAppointment(t, fixture.appointmentID, "canceled", 1)
	expireAvailabilityTrialAt(t, fixture.pair, time.Unix(fixture.clock.Load(), 0))
	assertScheduleError(t, fixture.cancel(t), http.StatusForbidden, "schedule_unavailable")
}

func TestPublicAppointmentCancellationMatchesTenantAndPhoneAndRespectsCurrentEligibility(t *testing.T) {
	fixture := newPublicCancellationFixture(t)
	otherRegistration := defaultOwnerRegistration()
	otherRegistration.Slug, otherRegistration.Email = "other-cancellation", "other-cancellation@example.test"
	foreign := createAvailabilityPair(t, fixture.owner, otherRegistration, 30, true)
	includeAvailabilityTrialTime(t, foreign, fixture.now)
	seedLookupClient(t, fixture.pair, "+551100000001")
	wrongPhone := fixture.body()
	wrongPhone["phone"] = "+551100000001"
	wrongID := fixture.body()
	wrongID["appointment_id"] = uuid.New()
	foreignPath := "/api/v1/public/establishments/" + foreign.slug + "/appointments/cancel"
	for _, response := range []*http.Response{
		fixture.anonymous.request(t, http.MethodPost, fixture.path+"/cancel", wrongPhone),
		fixture.anonymous.request(t, http.MethodPost, fixture.path+"/cancel", wrongID),
		fixture.anonymous.request(t, http.MethodPost, foreignPath, fixture.body()),
	} {
		assertScheduleError(t, response, http.StatusNotFound, "not_found")
		assertAvailabilityNoStore(t, response)
	}
	runLookupSQL(t, "UPDATE establishments SET logo_id = NULL WHERE id = $1", foreign.establishmentID)
	assertScheduleError(t, fixture.anonymous.request(t, http.MethodPost, foreignPath, fixture.body()), http.StatusNotFound, "not_found")
	assertBlockImpactAppointment(t, fixture.appointmentID, "scheduled", 0)
	runLookupSQL(t, "UPDATE establishments SET customer_change_deadline_minutes = 16 WHERE id = $1", fixture.pair.establishmentID)
	assertScheduleError(t, fixture.cancel(t), http.StatusConflict, "cancellation_deadline_passed")
	assertBlockImpactAppointment(t, fixture.appointmentID, "scheduled", 0)
	runLookupSQL(t, "UPDATE establishments SET customer_change_deadline_minutes = NULL WHERE id = $1", fixture.pair.establishmentID)
	runLookupSQL(t, "UPDATE services SET active = false WHERE id = $1", fixture.pair.serviceID)
	runLookupSQL(t, "UPDATE users SET active = false WHERE id = $1", fixture.pair.professionalID)
	runLookupSQL(t, "UPDATE professional_services SET active = false WHERE establishment_id = $1", fixture.pair.establishmentID)
	assertStatus(t, fixture.cancel(t), http.StatusNoContent)
}

func TestPublicAppointmentCancellationValidatesBeforeQuotaAndCountsDomainRefusals(t *testing.T) {
	fixture := newPublicCancellationFixture(t)
	request := fixture.startCancel(t, t.Context())
	request.Header.Del("Origin")
	response := finishScheduleRequest(t, request.Context(), startScheduleRequest(fixture.anonymous.client, request))
	assertScheduleError(t, response, http.StatusForbidden, "csrf_failed")
	assertAvailabilityNoStore(t, response)
	for _, version := range []any{nil, 0, "01", "-1", "9223372036854775808"} {
		badBody := fixture.body()
		badBody["version"] = version
		assertScheduleError(t, fixture.anonymous.request(t, http.MethodPost, fixture.path+"/cancel", badBody), http.StatusBadRequest, "validation_failed")
	}
	badBody := fixture.body()
	delete(badBody, "version")
	assertScheduleError(t, fixture.anonymous.request(t, http.MethodPost, fixture.path+"/cancel", badBody), http.StatusBadRequest, "validation_failed")
	badBody = fixture.body()
	badBody["reason"] = "Motivo fictício"
	assertScheduleError(t, fixture.anonymous.request(t, http.MethodPost, fixture.path+"/cancel", badBody), http.StatusBadRequest, "validation_failed")
	badBody = fixture.body()
	badBody["phone"] = strings.Repeat("x", 1024)
	assertScheduleError(t, fixture.anonymous.request(t, http.MethodPost, fixture.path+"/cancel", badBody), http.StatusRequestEntityTooLarge, "request_too_large")
	assertScheduleError(t, fixture.anonymous.request(t, http.MethodPost, fixture.path+"/cancel?unexpected=1", fixture.body()), http.StatusBadRequest, "validation_failed")
	assertStatus(t, fixture.cancel(t), http.StatusNoContent)
	assertStatus(t, fixture.cancel(t), http.StatusNoContent)
	for _, slug := range []string{"missing-one", "missing-two"} {
		for range 4 {
			path := "/api/v1/public/establishments/" + slug + "/appointments/cancel"
			assertScheduleError(t, fixture.anonymous.request(t, http.MethodPost, path, fixture.body()), http.StatusNotFound, "not_found")
		}
	}
	response = fixture.cancel(t)
	assertScheduleError(t, response, http.StatusTooManyRequests, "rate_limited")
	assertAvailabilityNoStore(t, response)
	if response.Header.Get("Retry-After") != "60" {
		t.Fatalf("Retry-After = %q, want 60", response.Header.Get("Retry-After"))
	}
}

func TestPublicAppointmentCancellationRollsBackWhenTheAuditCannotBeWritten(t *testing.T) {
	fixture := newPublicCancellationFixture(t)
	runLookupSQL(t, `ALTER TABLE appointment_state_changes ADD CONSTRAINT integration_reject_public_history CHECK (client_id IS NULL)`)
	t.Cleanup(func() {
		_, err := integrationPool.Exec(context.Background(), `ALTER TABLE appointment_state_changes DROP CONSTRAINT integration_reject_public_history`)
		if err != nil {
			t.Error(err)
		}
	})
	assertScheduleError(t, fixture.cancel(t), http.StatusInternalServerError, "internal_error")
	assertBlockImpactAppointment(t, fixture.appointmentID, "scheduled", 0)
}

func TestPublicAppointmentCancellationUsesCurrentTimeAfterWaitingForTheReservation(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		after  time.Duration
		status int
		code   string
	}{
		{"deadline passes", time.Minute, http.StatusConflict, "cancellation_deadline_passed"},
		{"agenda expires", 2 * time.Minute, http.StatusForbidden, "schedule_unavailable"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture := newPublicCancellationFixture(t)
			runLookupSQL(t, "UPDATE establishments SET customer_change_deadline_minutes = 15 WHERE id = $1", fixture.pair.establishmentID)
			expireAvailabilityTrialAt(t, fixture.pair, fixture.now.Add(2*time.Minute))
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			gate, err := integrationPool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer gate.Rollback(context.Background())
			if _, err := gate.Exec(ctx, "SELECT id FROM appointments WHERE id = $1 FOR UPDATE", fixture.appointmentID); err != nil {
				t.Fatal(err)
			}
			pending := startScheduleRequest(fixture.anonymous.client, fixture.startCancel(t, ctx))
			waitForBlockedDatabaseQuery(t, ctx, "LockPublicAppointmentForCancellation")
			fixture.clock.Store(fixture.now.Add(scenario.after).Unix())
			if err := gate.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			assertScheduleError(t, finishScheduleRequest(t, ctx, pending), scenario.status, scenario.code)
			assertBlockImpactAppointment(t, fixture.appointmentID, "scheduled", 0)
		})
	}
}

func TestPublicAppointmentCancellationSerializesConcurrentRequests(t *testing.T) {
	fixture := newPublicCancellationFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	gate, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback(context.Background())
	if _, err := gate.Exec(ctx, "SELECT id FROM appointments WHERE id = $1 FOR UPDATE", fixture.appointmentID); err != nil {
		t.Fatal(err)
	}
	first := startScheduleRequest(fixture.anonymous.client, fixture.startCancel(t, ctx))
	second := startScheduleRequest(fixture.anonymous.client, fixture.startCancel(t, ctx))
	waitForBlockedDatabaseQueryCount(t, ctx, "LockPublicAppointmentForCancellation", 2)
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	assertStatus(t, finishScheduleRequest(t, ctx, first), http.StatusNoContent)
	assertStatus(t, finishScheduleRequest(t, ctx, second), http.StatusNoContent)
	assertBlockImpactAppointment(t, fixture.appointmentID, "canceled", 1)
}

func TestPublicAppointmentCancellationDoesNotClaimAConcurrentBlockCancellation(t *testing.T) {
	fixture := newPublicCancellationFixture(t)
	location, err := time.LoadLocation(saoPauloScheduleZone)
	if err != nil {
		t.Fatal(err)
	}
	path := scheduleBlocksPath(fixture.pair.professionalID)
	block := map[string]any{
		"time_zone": saoPauloScheduleZone, "operation_key": uuid.NewString(),
		"starts_at": fixture.now.Add(15 * time.Minute).In(location).Format(time.RFC3339),
		"ends_at":   fixture.now.Add(45 * time.Minute).In(location).Format(time.RFC3339),
	}
	impact := readBlockImpact(t, fixture.owner.request(t, http.MethodPost, path, block), 1)
	block["impact_confirmation"] = blockImpactConfirmation(impact, "cancel_all", "Ajuste fictício")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	gate, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback(context.Background())
	if _, err := gate.Exec(ctx, "SELECT id FROM appointments WHERE id = $1 FOR UPDATE", fixture.appointmentID); err != nil {
		t.Fatal(err)
	}
	blockRequest := startScheduleRequest(fixture.owner.client, scheduleBlockRequest(t, ctx, fixture.owner, http.MethodPost, path, block))
	waitForBlockedDatabaseQuery(t, ctx, "CancelAppointmentsForBlock")
	cancellationRequest := startScheduleRequest(fixture.anonymous.client, fixture.startCancel(t, ctx))
	waitForBlockedDatabaseQuery(t, ctx, "LockEstablishmentForPublicCancellation")
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	assertStatus(t, finishScheduleRequest(t, ctx, blockRequest), http.StatusCreated)
	assertScheduleError(t, finishScheduleRequest(t, ctx, cancellationRequest), http.StatusNotFound, "not_found")
	assertBlockImpactAppointment(t, fixture.appointmentID, "canceled", 1)
}
