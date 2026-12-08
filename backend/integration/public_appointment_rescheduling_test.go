//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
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
