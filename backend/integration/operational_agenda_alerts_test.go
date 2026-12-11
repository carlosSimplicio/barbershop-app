//go:build integration

package integration_test

import (
	"net/http"
	"testing"
	"time"
)

func TestOperationalAgendaAlertsIdentifyInactiveItemsAndClearResolvedReservations(t *testing.T) {
	now := time.Date(2027, time.January, 4, 12, 0, 0, 0, time.UTC)
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return now })
	bothInactive := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, false)
	serviceInactive := bothInactive
	serviceInactive.professionalID = createServicesProfessional(t, app, "Profissional ativo", "alerta-ativo@example.test")
	professionalInactive := bothInactive
	professionalInactive.serviceID = createAgendaOptionsService(t, app, "Serviço ativo")
	bothActive := serviceInactive
	bothActive.serviceID = professionalInactive.serviceID

	first := seedBlockImpactAppointment(t, bothInactive, now.Add(time.Hour))
	second := seedBlockImpactAppointment(t, serviceInactive, now.Add(2*time.Hour))
	third := seedBlockImpactAppointment(t, professionalInactive, now.Add(3*time.Hour))
	seedBlockImpactAppointment(t, bothActive, now.Add(4*time.Hour))
	seedAvailabilityAppointment(t, bothInactive, now, now.Add(30*time.Minute), "scheduled")
	seedAvailabilityAppointment(t, bothInactive, now.Add(5*time.Hour), now.Add(6*time.Hour), "canceled")

	serviceStatus := "/api/v1/services/" + bothInactive.serviceID + "/status"
	assertStatus(t, app.request(t, http.MethodPut, serviceStatus, map[string]bool{"active": false}), http.StatusOK)
	assertStatus(t, app.request(t, http.MethodPost, "/api/v1/professionals/"+bothInactive.professionalID+"/deactivation", nil), http.StatusOK)

	const path = "/api/v1/appointments/alerts"
	read := func(client *testApplication, query string) agendaAlertsResult {
		t.Helper()
		response := client.request(t, http.MethodGet, path+query, nil)
		assertStatus(t, response, http.StatusOK)
		assertAvailabilityNoStore(t, response)
		var page agendaAlertsResult
		decodeJSON(t, response, &page)
		return page
	}
	page := read(app, "?limit=2")
	if page.TimeZone != saoPauloScheduleZone || !page.AsOf.Equal(now) || page.Limit != 2 || page.Offset != 0 || !page.HasMore || len(page.Items) != 2 {
		t.Fatalf("unexpected alert page: %+v", page)
	}
	assertAgendaAlert(t, page.Items[0], first.String(), true, true)
	assertAgendaAlert(t, page.Items[1], second.String(), true, false)
	page = read(app, "?limit=2&offset=2")
	if page.HasMore || page.Offset != 2 || len(page.Items) != 1 {
		t.Fatalf("expected one alert on the last page: %+v", page)
	}
	assertAgendaAlert(t, page.Items[0], third.String(), false, true)
	assertStatus(t, app.request(t, http.MethodGet, path+"?limit=0", nil), http.StatusBadRequest)

	staff := independentClient(t, app)
	assertStatus(t, staff.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email": "alerta-ativo@example.test", "password": "senha-temporaria",
	}), http.StatusOK)
	assertStatus(t, staff.request(t, http.MethodPost, "/api/v1/auth/password/change", map[string]string{
		"new_password": "senha-definitiva",
	}), http.StatusNoContent)
	assertScheduleError(t, staff.request(t, http.MethodGet, path, nil), http.StatusForbidden, "forbidden")
	foreign := independentClient(t, app)
	registration := defaultOwnerRegistration()
	registration.Slug, registration.Email = "foreign-agenda-alerts", "foreign-agenda-alerts@example.test"
	registerAndConfirmOwner(t, foreign, registration)
	if page := read(foreign, ""); len(page.Items) != 0 {
		t.Fatalf("read alerts from another establishment: %+v", page)
	}

	assertStatus(t, app.request(t, http.MethodPut, serviceStatus, map[string]bool{"active": true}), http.StatusOK)
	page = read(app, "")
	if len(page.Items) != 2 {
		t.Fatalf("reactivating the service should leave only professional impacts: %+v", page)
	}
	assertAgendaAlert(t, page.Items[0], first.String(), false, true)
	assertAgendaAlert(t, page.Items[1], third.String(), false, true)
	readAgendaStateUpdate(t, app.request(t, http.MethodPost, operationalCancellationPath(first), map[string]string{
		"version": "0", "reason": "Solicitação confirmada",
	}))
	expireAvailabilityTrialAt(t, bothInactive, time.Now().Add(-time.Minute))
	page = read(app, "")
	if len(page.Items) != 1 {
		t.Fatalf("canceled appointment appeared among read-only alerts: %+v", page)
	}
	assertAgendaAlert(t, page.Items[0], third.String(), false, true)
}

type agendaAlertsResult struct {
	TimeZone string              `json:"time_zone"`
	AsOf     time.Time           `json:"as_of"`
	Limit    int                 `json:"limit"`
	Offset   int                 `json:"offset"`
	HasMore  bool                `json:"has_more"`
	Items    []agendaAlertResult `json:"items"`
}

type agendaAlertResult struct {
	Appointment struct {
		ID    string `json:"id"`
		State string `json:"state"`
		Price int32  `json:"price_cents"`
	} `json:"appointment"`
	ServiceInactive      bool `json:"service_inactive"`
	ProfessionalInactive bool `json:"professional_inactive"`
}

func assertAgendaAlert(t *testing.T, result agendaAlertResult, id string, serviceInactive, professionalInactive bool) {
	t.Helper()
	if result.Appointment.ID != id || result.Appointment.State != "scheduled" || result.Appointment.Price != 1000 ||
		result.ServiceInactive != serviceInactive || result.ProfessionalInactive != professionalInactive {
		t.Fatalf("unexpected alert for %s: %+v", id, result)
	}
}
