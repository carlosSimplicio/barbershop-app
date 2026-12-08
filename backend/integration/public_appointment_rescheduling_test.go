//go:build integration

package integration_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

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
