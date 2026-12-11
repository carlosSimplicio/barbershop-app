//go:build integration

package integration_test

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	api "barbershop-app/backend/openapi/generated"

	"github.com/google/uuid"
)

type operationalAvailability struct {
	Date     string                     `json:"date"`
	TimeZone string                     `json:"time_zone"`
	Terms    api.PublicAppointmentTerms `json:"terms"`
	Slots    []availabilitySlotResult   `json:"slots"`
}

func TestOperationalAgendaAvailabilityUsesInternalWindowAndAuthorizedReservationTerms(t *testing.T) {
	now := time.Date(2027, time.February, 1, 12, 0, 0, 0, time.UTC)
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return now })
	registration := defaultOwnerRegistration()
	pair := createAvailabilityPair(t, app, registration, 45, true)
	includeAvailabilityTrialTime(t, pair, now)
	saveSchedule(t, app, pair.professionalID, []api.ProfessionalWorkPeriod{
		{Weekday: 1, StartTime: "08:45", EndTime: "11:00"},
		{Weekday: 3, StartTime: "09:00", EndTime: "10:00"},
	})
	assertStatus(t, app.request(t, http.MethodPatch, "/api/v1/establishment/settings", map[string]int{
		"minimum_booking_notice_minutes": 60, "booking_horizon_days": 1, "customer_change_deadline_minutes": 60,
	}), http.StatusNoContent)
	client := seedLookupClient(t, pair, lookupPhone)
	origin := uuid.New()
	seedLookupAppointment(t, pair, client, origin, now.Add(-15*time.Minute), "scheduled")
	seedLookupAppointment(t, pair, client, uuid.New(), now.Add(time.Hour), "scheduled")
	seedAvailabilityBlock(t, context.Background(), integrationPool, pair, now.Add(45*time.Minute), now.Add(time.Hour), false)
	const monday = "2027-02-01"
	const beyondHorizon = "2027-02-03"
	path := agendaAvailabilityPath(monday, pair.professionalID, pair.serviceID)
	assertAgendaAvailability(t, app.request(t, http.MethodGet, path, nil), monday, registration.TimeZone, 1000, 45)
	assertAgendaAvailability(t, app.request(t, http.MethodGet, path+"&appointment_id="+origin.String()+"&version=0", nil),
		monday, registration.TimeZone, 1000, 30,
		availabilitySlotResult{"2027-02-01T12:00:00Z", "2027-02-01T12:30:00Z"},
		availabilitySlotResult{"2027-02-01T12:15:00Z", "2027-02-01T12:45:00Z"},
		availabilitySlotResult{"2027-02-01T13:30:00Z", "2027-02-01T14:00:00Z"},
	)
	alternate := createAgendaOptionsService(t, app, "Barba")
	setProfessionalPair(t, app, pair.professionalID, alternate, true)
	assertAgendaAvailability(t, app.request(t, http.MethodGet, agendaAvailabilityPath(monday, pair.professionalID, alternate)+"&appointment_id="+origin.String()+"&version=0", nil),
		monday, registration.TimeZone, 2500, 45, availabilitySlotResult{"2027-02-01T12:00:00Z", "2027-02-01T12:45:00Z"},
	)
	assertScheduleError(t, app.request(t, http.MethodGet, path+"&appointment_id="+origin.String()+"&version=1", nil), http.StatusConflict, "appointment_changed")
	assertStatus(t, app.request(t, http.MethodGet, path+"&appointment_id="+origin.String(), nil), http.StatusBadRequest)
	assertAgendaAvailability(t, app.request(t, http.MethodGet, agendaAvailabilityPath(beyondHorizon, pair.professionalID, pair.serviceID), nil),
		beyondHorizon, registration.TimeZone, 1000, 45,
		availabilitySlotResult{"2027-02-03T12:00:00Z", "2027-02-03T12:45:00Z"},
		availabilitySlotResult{"2027-02-03T12:15:00Z", "2027-02-03T13:00:00Z"},
	)
	anonymous := independentClient(t, app)
	assertAvailabilityDay(t, anonymous.request(t, http.MethodGet, pair.path(beyondHorizon), nil), beyondHorizon, registration.TimeZone)
}

func TestOperationalAgendaAvailabilityRejectsForeignOriginsAndDestinations(t *testing.T) {
	now := time.Date(2027, time.February, 1, 12, 0, 0, 0, time.UTC)
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return now })
	pair := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, false)
	otherProfessional := pair
	otherProfessional.professionalID = createServicesProfessional(t, app, "Outra profissional", "agenda-horarios@example.test")
	setProfessionalPair(t, app, otherProfessional.professionalID, pair.serviceID, true)
	client := seedLookupClient(t, pair, lookupPhone)
	otherOrigin := uuid.New()
	seedLookupAppointment(t, otherProfessional, client, otherOrigin, now.Add(time.Hour), "scheduled")
	saveSchedule(t, app, pair.professionalID, []api.ProfessionalWorkPeriod{
		{Weekday: 1, StartTime: "09:00", EndTime: "09:30"},
	})
	otherRegistration := defaultOwnerRegistration()
	otherRegistration.Slug, otherRegistration.Email = "foreign-agenda", "agenda-foreign@example.test"
	foreign := createAvailabilityPair(t, independentClient(t, app), otherRegistration, 30, false)
	foreignOrigin := uuid.New()
	seedLookupAppointment(t, foreign, seedLookupClient(t, foreign, lookupPhone), foreignOrigin, now, "scheduled")

	const date = "2027-02-01"
	path := agendaAvailabilityPath(date, pair.professionalID, pair.serviceID)
	assertScheduleError(t, app.request(t, http.MethodGet, path+"&appointment_id="+foreignOrigin.String()+"&version=0", nil), http.StatusNotFound, "appointment_not_found")
	assertStatus(t, app.request(t, http.MethodGet, agendaAvailabilityPath(date, foreign.professionalID, foreign.serviceID), nil), http.StatusNotFound)
	professional := independentClient(t, app)
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email": "pro@" + pair.slug + ".example.test", "password": "senha-temporaria",
	}), http.StatusOK)
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/password/change", map[string]string{"new_password": "senha-definitiva"}), http.StatusNoContent)
	assertScheduleError(t, professional.request(t, http.MethodGet, path+"&appointment_id="+otherOrigin.String()+"&version=0", nil), http.StatusNotFound, "appointment_not_found")
	assertScheduleError(t, professional.request(t, http.MethodGet, agendaAvailabilityPath(date, otherProfessional.professionalID, pair.serviceID), nil), http.StatusForbidden, "forbidden")
	assertAgendaAvailability(t, professional.request(t, http.MethodGet, path, nil), date, defaultOwnerRegistration().TimeZone, 1000, 30,
		availabilitySlotResult{"2027-02-01T12:00:00Z", "2027-02-01T12:30:00Z"},
	)
}

func agendaAvailabilityPath(date, professionalID, serviceID string) string {
	return "/api/v1/appointments/availability?" + (url.Values{
		"date": {date}, "professional_id": {professionalID}, "service_id": {serviceID},
	}).Encode()
}

func assertAgendaAvailability(t *testing.T, response *http.Response, date, zone string, price, duration int32, want ...availabilitySlotResult) {
	t.Helper()
	assertStatus(t, response, http.StatusOK)
	assertAvailabilityNoStore(t, response)
	var actual operationalAvailability
	decodeJSON(t, response, &actual)
	if actual.Date != date || actual.TimeZone != zone || actual.Terms.PriceCents != price || actual.Terms.DurationMinutes != duration ||
		actual.Slots == nil || !slices.Equal(actual.Slots, want) {
		t.Fatalf("operational availability = %+v, want %s / %s / %d / %d / %v", actual, date, zone, price, duration, want)
	}
}
