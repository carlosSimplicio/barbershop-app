//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"testing"
	"time"

	api "barbershop-app/backend/openapi/generated"
	"github.com/google/uuid"
)

type publicReschedulingFixture struct {
	publicBookingFixture
	appointmentID string
}

func newPublicReschedulingFixture(t *testing.T) publicReschedulingFixture {
	t.Helper()
	booking := newPublicBookingFixture(t)
	confirmed := decodePublicAppointment(t, booking.post(t, booking.input))
	return publicReschedulingFixture{publicBookingFixture: booking, appointmentID: confirmed["id"].(string)}
}

func (fixture publicReschedulingFixture) postOptions(t *testing.T, input map[string]any) *http.Response {
	t.Helper()
	return fixture.anonymous.request(t, http.MethodPost, fixture.path+"/reschedule/options", input)
}

func (fixture publicReschedulingFixture) reservationInput() map[string]any {
	return map[string]any{"phone": fixture.input["phone"], "appointment_id": fixture.appointmentID}
}

func (fixture publicReschedulingFixture) version(t *testing.T) string {
	t.Helper()
	response := fixture.postOptions(t, fixture.reservationInput())
	assertStatus(t, response, http.StatusOK)
	var options struct {
		Reservation struct {
			Version string `json:"version"`
		} `json:"reservation"`
	}
	decodeJSON(t, response, &options)
	return options.Reservation.Version
}

func (fixture publicReschedulingFixture) availabilityInput(t *testing.T) map[string]any {
	t.Helper()
	input := fixture.reservationInput()
	input["version"] = fixture.version(t)
	input["service_id"] = fixture.pair.serviceID
	input["professional_id"] = fixture.pair.professionalID
	input["date"] = fixture.now.Format(time.DateOnly)
	return input
}

func (fixture publicReschedulingFixture) postAvailability(t *testing.T, input map[string]any) *http.Response {
	t.Helper()
	return fixture.anonymous.request(t, http.MethodPost, fixture.path+"/reschedule/availability", input)
}

func (fixture publicReschedulingFixture) confirmationInput(t *testing.T, start time.Time) map[string]any {
	t.Helper()
	input := fixture.availabilityInput(t)
	delete(input, "date")
	input["starts_at"] = start.UTC().Format(time.RFC3339)
	input["time_zone"] = saoPauloScheduleZone
	input["expected_price_cents"] = fixture.input["expected_price_cents"]
	input["expected_duration_minutes"] = fixture.input["expected_duration_minutes"]
	input["operation_key"] = uuid.NewString()
	return input
}

func (fixture publicReschedulingFixture) postRescheduling(t *testing.T, input map[string]any) *http.Response {
	t.Helper()
	return fixture.anonymous.request(t, http.MethodPost, fixture.path+"/reschedule", input)
}

func (fixture publicReschedulingFixture) startRescheduling(t *testing.T, ctx context.Context, input map[string]any) *http.Request {
	t.Helper()
	requestFixture := fixture.publicBookingFixture
	requestFixture.path += "/reschedule"
	return requestFixture.start(t, ctx, input)
}

func TestPublicReschedulingConfirmsNewServiceAndProfessionalExactlyOnce(t *testing.T) {
	fixture := newPublicReschedulingFixture(t)
	professional := createServicesProfessional(t, fixture.owner, "Outra profissional", "rescheduling-professional@example.test")
	response := fixture.owner.request(t, http.MethodPost, "/api/v1/services", map[string]any{"name": "Outro serviço", "price_cents": 2400, "duration_minutes": 60})
	assertStatus(t, response, http.StatusCreated)
	var destination offeringRecord
	decodeJSON(t, response, &destination)
	setProfessionalPair(t, fixture.owner, professional, destination.ID, true)
	saveSchedule(t, fixture.owner, professional, []api.ProfessionalWorkPeriod{{Weekday: 1, StartTime: "09:00", EndTime: "11:30"}})
	start := fixture.now.Add(75 * time.Minute)
	input := fixture.confirmationInput(t, start)
	input["service_id"], input["professional_id"] = destination.ID, professional

	response = fixture.postRescheduling(t, input)
	assertStatus(t, response, http.StatusConflict)
	var conflict struct {
		Code          string                     `json:"code"`
		CurrentTerms  api.PublicAppointmentTerms `json:"current_terms"`
		SlotAvailable bool                       `json:"slot_available"`
	}
	decodeJSON(t, response, &conflict)
	if conflict.Code != "terms_changed" || conflict.CurrentTerms.PriceCents != 2400 || conflict.CurrentTerms.DurationMinutes != 60 || !conflict.SlotAvailable {
		t.Fatalf("expected changed destination terms: %+v", conflict)
	}
	input["expected_price_cents"], input["expected_duration_minutes"] = 2400, 60
	for range 2 {
		response := fixture.postRescheduling(t, input)
		assertStatus(t, response, http.StatusOK)
		assertAvailabilityNoStore(t, response)
		var confirmation struct {
			Reservation api.PublicReschedulingReservation `json:"reservation"`
		}
		decodeJSON(t, response, &confirmation)
		reservation := confirmation.Reservation
		if reservation.Id.String() != fixture.appointmentID || reservation.ServiceId.String() != destination.ID || reservation.ProfessionalId.String() != professional ||
			!reservation.StartsAt.Equal(start) || !reservation.EndsAt.Equal(start.Add(time.Hour)) {
			t.Fatalf("unexpected rescheduled reservation: %+v", reservation)
		}
	}
	var count int
	err := integrationPool.QueryRow(t.Context(), `SELECT count(*) FROM appointment_reschedule_revisions AS h
		JOIN appointments AS a ON (a.id, a.establishment_id, a.client_id) = (h.appointment_id, h.establishment_id, h.client_id)
		WHERE a.id = $1 AND a.state = 'scheduled' AND h.previous_service_id = $2 AND h.previous_professional_id = $3
		  AND h.previous_price_cents = 1000 AND h.previous_duration_minutes = 30 AND h.previous_version = 0
		  AND h.new_price_cents = 2400 AND h.new_duration_minutes = 60 AND h.new_version = a.schedule_version
		  AND h.previous_starts_at = $4 AND h.new_starts_at = $5 AND octet_length(h.request_digest) = 32`,
		fixture.appointmentID, fixture.pair.serviceID, fixture.pair.professionalID, fixture.now.Add(15*time.Minute), start).Scan(&count)
	if err != nil || count != 1 {
		t.Fatalf("expected exactly one matching revision: count=%d err=%v", count, err)
	}
	input["starts_at"] = start.Add(15 * time.Minute).Format(time.RFC3339)
	assertScheduleError(t, fixture.postRescheduling(t, input), http.StatusConflict, "operation_conflict")
	input["operation_key"] = uuid.NewString()
	assertScheduleError(t, fixture.postRescheduling(t, input), http.StatusConflict, "appointment_changed")
}

func TestPublicReschedulingPreservesOriginalOnConflictAndFailedAudit(t *testing.T) {
	fixture := newPublicReschedulingFixture(t)
	blockedStart := fixture.now.Add(time.Hour)
	input := fixture.confirmationInput(t, blockedStart)
	seedAvailabilityBlock(t, t.Context(), integrationPool, fixture.pair, blockedStart, blockedStart.Add(15*time.Minute), false)
	assertScheduleError(t, fixture.postRescheduling(t, input), http.StatusConflict, "slot_unavailable")
	assertReschedulingState(t, fixture, 0, fixture.now.Add(15*time.Minute))

	occupiedStart := blockedStart.Add(30 * time.Minute).Format(time.RFC3339)
	otherBooking := maps.Clone(fixture.input)
	otherBooking["operation_key"], otherBooking["starts_at"] = uuid.NewString(), occupiedStart
	decodePublicAppointment(t, fixture.post(t, otherBooking))
	input["starts_at"] = occupiedStart
	assertScheduleError(t, fixture.postRescheduling(t, input), http.StatusConflict, "slot_unavailable")
	assertReschedulingState(t, fixture, 0, fixture.now.Add(15*time.Minute))

	input["starts_at"] = blockedStart.Add(time.Hour).Format(time.RFC3339)
	runLookupSQL(t, "ALTER TABLE appointment_reschedule_revisions ADD CONSTRAINT test_revision_failure CHECK (false) NOT VALID")
	t.Cleanup(func() {
		if _, err := integrationPool.Exec(context.Background(), "ALTER TABLE appointment_reschedule_revisions DROP CONSTRAINT test_revision_failure"); err != nil {
			t.Error(err)
		}
	})
	assertScheduleError(t, fixture.postRescheduling(t, input), http.StatusInternalServerError, "internal_error")
	assertReschedulingState(t, fixture, 0, fixture.now.Add(15*time.Minute))
}

func TestPublicReschedulingSerializesConcurrentReplaysAndRejectsStaleVersions(t *testing.T) {
	fixture := newPublicReschedulingFixture(t)
	runLookupSQL(t, "UPDATE services SET price_cents = 2000, duration_minutes = 45 WHERE id = $1", fixture.pair.serviceID)
	start := fixture.now.Add(time.Hour)
	input := fixture.confirmationInput(t, start)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	first := startScheduleRequest(fixture.anonymous.client, fixture.startRescheduling(t, ctx, input))
	second := startScheduleRequest(fixture.anonymous.client, fixture.startRescheduling(t, ctx, input))
	for _, response := range []*http.Response{finishScheduleRequest(t, ctx, first), finishScheduleRequest(t, ctx, second)} {
		assertStatus(t, response, http.StatusOK)
		response.Body.Close()
	}
	assertReschedulingState(t, fixture, 1, start)

	next := fixture.confirmationInput(t, start.Add(15*time.Minute))
	other := maps.Clone(next)
	other["operation_key"] = uuid.NewString()
	other["starts_at"] = start.Add(30 * time.Minute).Format(time.RFC3339)
	first = startScheduleRequest(fixture.anonymous.client, fixture.startRescheduling(t, ctx, next))
	second = startScheduleRequest(fixture.anonymous.client, fixture.startRescheduling(t, ctx, other))
	winners := 0
	for _, response := range []*http.Response{finishScheduleRequest(t, ctx, first), finishScheduleRequest(t, ctx, second)} {
		if response.StatusCode == http.StatusOK {
			winners++
			response.Body.Close()
			continue
		}
		assertScheduleError(t, response, http.StatusConflict, "appointment_changed")
	}
	if winners != 1 {
		t.Fatalf("expected exactly one write from the current version, got %d", winners)
	}
	assertScheduleError(t, fixture.postRescheduling(t, input), http.StatusConflict, "appointment_changed")
}

func TestPublicReschedulingRechecksDeadlineAndTrialAfterProfessionalLock(t *testing.T) {
	for _, scenario := range []struct {
		name, code string
		status     int
		advance    func(*testing.T, publicReschedulingFixture)
	}{
		{"deadline", "rescheduling_deadline_passed", http.StatusConflict, func(t *testing.T, fixture publicReschedulingFixture) {
			fixture.clock.Store(fixture.now.Add(time.Second).Unix())
		}},
		{"trial", "schedule_unavailable", http.StatusForbidden, func(t *testing.T, fixture publicReschedulingFixture) {
			expireAvailabilityTrialAt(t, fixture.pair, fixture.now)
		}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture := newPublicReschedulingFixture(t)
			runLookupSQL(t, "UPDATE establishments SET customer_change_deadline_minutes = 15 WHERE id = $1", fixture.pair.establishmentID)
			input := fixture.confirmationInput(t, fixture.now.Add(time.Hour))
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			tx, err := integrationPool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(t.Context())
			if _, err := tx.Exec(ctx, "SELECT id FROM users WHERE id = $1 FOR UPDATE", fixture.pair.professionalID); err != nil {
				t.Fatal(err)
			}
			pending := startScheduleRequest(fixture.anonymous.client, fixture.startRescheduling(t, ctx, input))
			waitForBlockedDatabaseQuery(t, ctx, "LockProfessionalUser")
			scenario.advance(t, fixture)
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			assertScheduleError(t, finishScheduleRequest(t, ctx, pending), scenario.status, scenario.code)
			assertReschedulingState(t, fixture, 0, fixture.now.Add(15*time.Minute))
		})
	}
}

func TestPublicReschedulingRollsBackWhenTemporalLimitsExpireDuringOccupancyWait(t *testing.T) {
	for _, scenario := range []struct {
		name, code       string
		deadline, notice int
	}{
		{"source deadline", "rescheduling_deadline_passed", 15, 0},
		{"destination notice", "slot_unavailable", 0, 60},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture := newPublicReschedulingFixture(t)
			runLookupSQL(t, "UPDATE establishments SET customer_change_deadline_minutes = $1, minimum_booking_notice_minutes = $2 WHERE id = $3",
				scenario.deadline, scenario.notice, fixture.pair.establishmentID)
			input := fixture.confirmationInput(t, fixture.now.Add(time.Hour))
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			tx, err := integrationPool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(t.Context())
			if _, err := tx.Exec(ctx, "LOCK TABLE professional_schedule_blocks IN ACCESS EXCLUSIVE MODE"); err != nil {
				t.Fatal(err)
			}
			move := startScheduleRequest(fixture.anonymous.client, fixture.startRescheduling(t, ctx, input))
			waitForBlockedDatabaseQuery(t, ctx, "ListUnblockedPublicAvailabilityCandidates")
			fixture.clock.Store(fixture.now.Add(time.Second).Unix())
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			assertScheduleError(t, finishScheduleRequest(t, ctx, move), http.StatusConflict, scenario.code)
			assertReschedulingState(t, fixture, 0, fixture.now.Add(15*time.Minute))
		})
	}
}

func TestPublicCancellationRejectsTheVersionReadBeforeConcurrentRescheduling(t *testing.T) {
	fixture := newPublicReschedulingFixture(t)
	start := fixture.now.Add(time.Hour)
	input := fixture.confirmationInput(t, start)
	lookup := func() api.PublicAppointmentLookupItem {
		page := readLookupPage(t, fixture.anonymous.request(t, http.MethodPost, lookupPath(fixture.pair.slug), lookupBody(fixture.input["phone"].(string), "")))
		assertLookupIDs(t, page.Appointments, []uuid.UUID{uuid.MustParse(fixture.appointmentID)})
		return page.Appointments[0]
	}
	before := lookup()
	stale := fixture.reservationInput()
	stale["version"] = before.Version
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	gate, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback(context.Background())
	if _, err := gate.Exec(ctx, "LOCK TABLE professional_schedule_blocks IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	cancellation := fixture.publicBookingFixture
	cancellation.path += "/cancel"
	move := startScheduleRequest(fixture.anonymous.client, fixture.startRescheduling(t, ctx, input))
	waitForBlockedDatabaseQuery(t, ctx, "ListUnblockedPublicAvailabilityCandidates")
	stop := startScheduleRequest(fixture.anonymous.client, cancellation.start(t, ctx, stale))
	waitForBlockedDatabaseQuery(t, ctx, "LockEstablishmentForPublicCancellation")
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	response := finishScheduleRequest(t, ctx, move)
	assertStatus(t, response, http.StatusOK)
	var confirmed api.PublicReschedulingConfirmation
	decodeJSON(t, response, &confirmed)
	response = finishScheduleRequest(t, ctx, stop)
	assertAvailabilityNoStore(t, response)
	assertScheduleError(t, response, http.StatusConflict, "appointment_changed")
	assertReschedulingState(t, fixture, 1, start)
	assertBlockImpactAppointment(t, before.Id, "scheduled", 0)
	current := lookup()
	if before.Version == current.Version || current.Version != confirmed.Reservation.Version || !current.StartsAt.Equal(start) {
		t.Fatalf("lookup did not return the confirmed version and start: %+v", current)
	}
	accepted := maps.Clone(stale)
	accepted["version"] = current.Version
	for range 2 {
		response := fixture.anonymous.request(t, http.MethodPost, cancellation.path, accepted)
		assertStatus(t, response, http.StatusNoContent)
		response.Body.Close()
	}
	assertScheduleError(t, fixture.anonymous.request(t, http.MethodPost, cancellation.path, stale), http.StatusConflict, "appointment_changed")
	assertBlockImpactAppointment(t, before.Id, "canceled", 1)
}

func assertReschedulingState(t *testing.T, fixture publicReschedulingFixture, wantVersion int64, wantStart time.Time) {
	t.Helper()
	var version, revisions int64
	var startsAt time.Time
	var duration, price int
	if err := integrationPool.QueryRow(t.Context(), `SELECT schedule_version, starts_at, price_cents, duration_minutes,
		(SELECT count(*) FROM appointment_reschedule_revisions WHERE appointment_id = $1)
		FROM appointments WHERE id = $1 AND state = 'scheduled'`, fixture.appointmentID).
		Scan(&version, &startsAt, &price, &duration, &revisions); err != nil {
		t.Fatal(err)
	}
	if version != wantVersion || revisions != wantVersion || !startsAt.Equal(wantStart) || price != 1000 || duration != 30 {
		t.Fatalf("unexpected booking after rescheduling, version %d, start %s, revisions %d, price %d, duration %d",
			version, startsAt, revisions, price, duration)
	}
}

func TestPublicReschedulingAvailabilityTimesOutWaitingForDatabase(t *testing.T) {
	fixture := newPublicReschedulingFixture(t)
	input := fixture.availabilityInput(t)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	tx, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	if _, err := tx.Exec(ctx, "LOCK TABLE professional_schedule_blocks IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	requestFixture := fixture.publicBookingFixture
	requestFixture.path += "/reschedule/availability"
	request := requestFixture.start(t, ctx, input)
	response := finishScheduleRequest(t, ctx, startScheduleRequest(fixture.anonymous.client, request))
	assertScheduleError(t, response, http.StatusServiceUnavailable, "availability_busy")
	assertAvailabilityNoStore(t, response)
}

func TestPublicReschedulingAvailabilityUsesApplicableTermsAndOnlyIgnoresItsOwnReservation(t *testing.T) {
	fixture := newPublicReschedulingFixture(t)
	input := fixture.availabilityInput(t)
	secondBooking := make(map[string]any)
	for key, value := range fixture.input {
		secondBooking[key] = value
	}
	secondBooking["operation_key"] = uuid.NewString()
	secondBooking["starts_at"] = fixture.now.Add(time.Hour).Format(time.RFC3339)
	decodePublicAppointment(t, fixture.post(t, secondBooking))
	runLookupSQL(t, "UPDATE services SET price_cents = 2200, duration_minutes = 60 WHERE id = $1", fixture.pair.serviceID)
	response := fixture.postAvailability(t, input)
	assertAvailabilityNoStore(t, response)
	assertStatus(t, response, http.StatusOK)
	var day struct {
		Terms struct {
			PriceCents      int `json:"price_cents"`
			DurationMinutes int `json:"duration_minutes"`
		} `json:"terms"`
		Slots []struct {
			StartsAt time.Time `json:"starts_at"`
			EndsAt   time.Time `json:"ends_at"`
		} `json:"slots"`
	}
	decodeJSON(t, response, &day)
	if day.Terms.PriceCents != 1000 || day.Terms.DurationMinutes != 30 {
		t.Fatalf("expected original terms, got %+v", day.Terms)
	}
	foundSelfOverlap := false
	for _, slot := range day.Slots {
		if slot.StartsAt.Equal(fixture.now.Add(30*time.Minute)) && slot.EndsAt.Equal(fixture.now.Add(time.Hour)) {
			foundSelfOverlap = true
		}
		if slot.StartsAt.Before(fixture.now.Add(90*time.Minute)) && slot.EndsAt.After(fixture.now.Add(time.Hour)) {
			t.Fatalf("slot overlaps another reservation: %+v", slot)
		}
	}
	if !foundSelfOverlap {
		t.Fatal("a slot overlapping only the booking being edited should be offered")
	}
	response = fixture.owner.request(t, http.MethodPost, "/api/v1/services", map[string]any{"name": "Outro serviço", "price_cents": 2400, "duration_minutes": 60})
	assertStatus(t, response, http.StatusCreated)
	var destination offeringRecord
	decodeJSON(t, response, &destination)
	setProfessionalPair(t, fixture.owner, fixture.pair.professionalID, destination.ID, true)
	input["service_id"] = destination.ID
	response = fixture.postAvailability(t, input)
	assertStatus(t, response, http.StatusOK)
	decodeJSON(t, response, &day)
	if day.Terms.PriceCents != 2400 || day.Terms.DurationMinutes != 60 || len(day.Slots) == 0 {
		t.Fatalf("expected destination terms and slots, got %+v", day)
	}
	for _, slot := range day.Slots {
		if slot.EndsAt.Sub(slot.StartsAt) != time.Hour {
			t.Fatalf("destination slot did not use full service duration: %+v", slot)
		}
	}
	otherProfessional := createServicesProfessional(t, fixture.owner, "Outra profissional", "other-professional@example.test")
	setProfessionalPair(t, fixture.owner, otherProfessional, destination.ID, true)
	saveSchedule(t, fixture.owner, otherProfessional, []api.ProfessionalWorkPeriod{{Weekday: 1, StartTime: "09:00", EndTime: "11:30"}})
	input["professional_id"] = otherProfessional
	response = fixture.postAvailability(t, input)
	assertStatus(t, response, http.StatusOK)
	decodeJSON(t, response, &day)
	sameStart := false
	for _, slot := range day.Slots {
		if slot.StartsAt.Equal(fixture.now.Add(15 * time.Minute)) {
			sameStart = true
		}
	}
	if !sameStart {
		t.Fatal("another professional can take the original start")
	}
	input["version"] = "1"
	assertScheduleError(t, fixture.postAvailability(t, input), http.StatusConflict, "appointment_changed")
}

func TestPublicReschedulingOptionsMatchTheReservationAndItsActiveDestinations(t *testing.T) {
	fixture := newPublicReschedulingFixture(t)
	response := fixture.postOptions(t, fixture.reservationInput())
	assertAvailabilityNoStore(t, response)
	assertStatus(t, response, http.StatusOK)
	var result struct {
		Reservation struct {
			ID              string `json:"id"`
			Version         string `json:"version"`
			ServiceID       string `json:"service_id"`
			ProfessionalID  string `json:"professional_id"`
			PriceCents      int    `json:"price_cents"`
			DurationMinutes int    `json:"duration_minutes"`
		} `json:"reservation"`
		Catalog struct {
			TimeZone string `json:"time_zone"`
			Services []struct {
				ID string `json:"id"`
			} `json:"services"`
		} `json:"catalog"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if got := result.Reservation; got.ID != fixture.appointmentID || got.Version == "" || got.ServiceID != fixture.pair.serviceID ||
		got.ProfessionalID != fixture.pair.professionalID || got.PriceCents != 1000 || got.DurationMinutes != 30 {
		t.Fatalf("wrong reservation: %+v", got)
	}
	if result.Catalog.TimeZone != saoPauloScheduleZone || len(result.Catalog.Services) != 1 || result.Catalog.Services[0].ID != fixture.pair.serviceID {
		t.Fatalf("wrong catalog: %+v", result.Catalog)
	}
	runLookupSQL(t, "UPDATE establishments SET customer_change_deadline_minutes = 16 WHERE id = $1", fixture.pair.establishmentID)
	assertScheduleError(t, fixture.postOptions(t, fixture.reservationInput()), http.StatusConflict, "rescheduling_deadline_passed")
	runLookupSQL(t, "UPDATE establishments SET customer_change_deadline_minutes = 15 WHERE id = $1", fixture.pair.establishmentID)
	runLookupSQL(t, "UPDATE services SET active = false WHERE id = $1", fixture.pair.serviceID)
	response = fixture.postOptions(t, fixture.reservationInput())
	assertStatus(t, response, http.StatusOK)
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if len(result.Catalog.Services) != 0 || result.Reservation.ID != fixture.appointmentID {
		t.Fatal("an inactive original service should be displayed on the reservation only")
	}
	fixture.clock.Store(fixture.now.Add(15 * time.Minute).Unix())
	assertScheduleError(t, fixture.postOptions(t, fixture.reservationInput()), http.StatusNotFound, "not_found")
}

func TestPublicReschedulingOptionsIsolateTenantAndApplyQuotaAfterValidation(t *testing.T) {
	fixture := newPublicReschedulingFixture(t)
	wrongPhone := fixture.reservationInput()
	wrongPhone["phone"] = "+551100000001"
	wrongID := fixture.reservationInput()
	wrongID["appointment_id"] = uuid.New()
	foreignRegistration := defaultOwnerRegistration()
	foreignRegistration.Slug, foreignRegistration.Email = "other-rescheduling", "other-rescheduling@example.test"
	foreign := createAvailabilityPair(t, fixture.owner, foreignRegistration, 30, true)
	includeAvailabilityTrialTime(t, foreign, fixture.now)
	foreignPath := "/api/v1/public/establishments/" + foreign.slug + "/appointments/reschedule/options"
	requestFixture := fixture.publicBookingFixture
	requestFixture.path += "/reschedule/options"
	request := requestFixture.start(t, t.Context(), fixture.reservationInput())
	request.Header.Del("Origin")
	response := finishScheduleRequest(t, request.Context(), startScheduleRequest(fixture.anonymous.client, request))
	assertScheduleError(t, response, http.StatusForbidden, "csrf_failed")
	assertAvailabilityNoStore(t, response)
	assertScheduleError(t, fixture.postOptions(t, map[string]any{"phone": "invalid"}), http.StatusBadRequest, "validation_failed")
	for _, response := range []*http.Response{
		fixture.postOptions(t, wrongPhone),
		fixture.postOptions(t, wrongID),
		fixture.anonymous.request(t, http.MethodPost, foreignPath, fixture.reservationInput()),
	} {
		assertScheduleError(t, response, http.StatusNotFound, "not_found")
		assertAvailabilityNoStore(t, response)
	}
	expireAvailabilityTrialAt(t, fixture.pair, fixture.now)
	assertScheduleError(t, fixture.postOptions(t, wrongID), http.StatusForbidden, "schedule_unavailable")
	for range 6 {
		assertScheduleError(t, fixture.anonymous.request(t, http.MethodPost, foreignPath, fixture.reservationInput()), http.StatusNotFound, "not_found")
	}
	response = fixture.postOptions(t, fixture.reservationInput())
	assertScheduleError(t, response, http.StatusTooManyRequests, "rate_limited")
	assertAvailabilityNoStore(t, response)
	if response.Header.Get("Retry-After") != "60" {
		t.Fatalf("Retry-After = %q, want 60", response.Header.Get("Retry-After"))
	}
}

func TestPublicReschedulingReplayAfterTimeZoneChangeAsksToReload(t *testing.T) {
	fixture := newPublicReschedulingFixture(t)
	input := fixture.confirmationInput(t, fixture.now.Add(time.Hour))
	assertStatus(t, fixture.postRescheduling(t, input), http.StatusOK)
	// The product forbids this change once a reservation exists; the guard keeps
	// a replay from returning data the client cannot render in its zone.
	runLookupSQL(t, "UPDATE establishments SET time_zone = 'America/Manaus' WHERE id = $1", fixture.pair.establishmentID)
	assertScheduleError(t, fixture.postRescheduling(t, input), http.StatusConflict, "time_zone_changed")
	assertReschedulingState(t, fixture, 1, fixture.now.Add(time.Hour))
}

func TestPublicReschedulingConcurrentKeyReuseForAnotherAppointmentIsAConflict(t *testing.T) {
	fixture := newPublicReschedulingFixture(t)
	otherBooking := maps.Clone(fixture.input)
	otherBooking["operation_key"], otherBooking["starts_at"] = uuid.NewString(), fixture.now.Add(2*time.Hour).Format(time.RFC3339)
	other := decodePublicAppointment(t, fixture.post(t, otherBooking))["id"].(string)
	input := fixture.confirmationInput(t, fixture.now.Add(time.Hour))
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	// An uncommitted revision for another appointment holds the key, as a
	// concurrent request that has not committed yet would.
	tx, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, `INSERT INTO appointment_reschedule_revisions (
			establishment_id, appointment_id, client_id, changed_at, operation_key, request_digest, previous_version, new_version,
			previous_starts_at, previous_ends_at, previous_service_id, previous_professional_id, previous_price_cents, previous_duration_minutes,
			new_starts_at, new_ends_at, new_service_id, new_professional_id, new_price_cents, new_duration_minutes)
		SELECT establishment_id, id, client_id, now(), $2, '\x00', 0, 1,
			starts_at, ends_at, service_id, professional_id, price_cents, duration_minutes,
			starts_at, ends_at, service_id, professional_id, price_cents, duration_minutes
		FROM appointments WHERE id = $1`, other, input["operation_key"]); err != nil {
		t.Fatal(err)
	}
	pending := startScheduleRequest(fixture.anonymous.client, fixture.startRescheduling(t, ctx, input))
	waitForBlockedDatabaseQuery(t, ctx, "RecordAppointmentReschedule")
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	assertScheduleError(t, finishScheduleRequest(t, ctx, pending), http.StatusConflict, "operation_conflict")
	assertReschedulingState(t, fixture, 0, fixture.now.Add(15*time.Minute))
}
