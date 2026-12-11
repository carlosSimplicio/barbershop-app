//go:build integration

package integration_test

import (
	"net/http"
	"reflect"
	"testing"
	"time"

	api "barbershop-app/backend/openapi/generated"
)

func TestOperationalAgendaOptionsRequireEligiblePairsAndRespectRoles(t *testing.T) {
	app := newTestApplication(t)
	pair := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, false)
	second := createServicesProfessional(t, app, "Outra profissional", "outra@example.test")
	inactive := createServicesProfessional(t, app, "Profissional inativa", "inativa@example.test")
	setProfessionalPair(t, app, second, pair.serviceID, true)
	setProfessionalPair(t, app, inactive, pair.serviceID, true)
	runLookupSQL(t, "UPDATE users SET active = false WHERE id = $1", inactive)

	otherService := createAgendaOptionsService(t, app, "Barba")
	setProfessionalPair(t, app, second, otherService, true)
	setProfessionalPair(t, app, pair.professionalID, otherService, true)
	setProfessionalPair(t, app, pair.professionalID, otherService, false)
	inactiveService := createAgendaOptionsService(t, app, "Serviço inativo")
	setProfessionalPair(t, app, pair.professionalID, inactiveService, true)
	runLookupSQL(t, "UPDATE services SET active = false WHERE id = $1", inactiveService)
	createAgendaOptionsService(t, app, "Serviço sem vínculo")

	otherRegistration := defaultOwnerRegistration()
	otherRegistration.Slug, otherRegistration.Email = "other-agenda-options", "options@example.test"
	other := independentClient(t, app)
	foreign := createAvailabilityPair(t, other, otherRegistration, 30, false)

	path := "/api/v1/appointments/options"
	ownerPage := readAgendaOptions(t, app.request(t, http.MethodGet, path, nil))
	if len(ownerPage.Services) != 2 || ownerPage.TimeZone != defaultOwnerRegistration().TimeZone {
		t.Fatalf("unexpected owner options: %+v", ownerPage)
	}
	if got := agendaOptionPairs(ownerPage); !reflect.DeepEqual(got, map[string][]string{
		pair.serviceID: {second, pair.professionalID},
		otherService:   {second},
	}) {
		t.Fatalf("owner options = %v", got)
	}
	if item := ownerPage.Services[0]; item.Id.String() != otherService || item.Name != "Barba" || item.PriceCents != 2500 || item.DurationMinutes != 45 {
		t.Fatalf("unexpected service terms: %+v", item)
	}
	foreignPage := readAgendaOptions(t, other.request(t, http.MethodGet, path, nil))
	if got := agendaOptionPairs(foreignPage); !reflect.DeepEqual(got, map[string][]string{foreign.serviceID: {foreign.professionalID}}) {
		t.Fatalf("options crossed establishments: %v", got)
	}

	professional := independentClient(t, app)
	assertScheduleError(t, professional.request(t, http.MethodGet, path, nil), http.StatusUnauthorized, "authentication_required")
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email": "pro@" + pair.slug + ".example.test", "password": "senha-temporaria",
	}), http.StatusOK)
	assertScheduleError(t, professional.request(t, http.MethodGet, path, nil), http.StatusForbidden, "password_change_required")
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/password/change", map[string]string{"new_password": "senha-definitiva"}), http.StatusNoContent)
	page := readAgendaOptions(t, professional.request(t, http.MethodGet, path, nil))
	if got := agendaOptionPairs(page); !reflect.DeepEqual(got, map[string][]string{pair.serviceID: {pair.professionalID}}) {
		t.Fatalf("professional options = %v", got)
	}

	expireAvailabilityTrialAt(t, pair, time.Now().Add(-time.Minute))
	archived := readAgendaOptions(t, professional.request(t, http.MethodGet, path, nil))
	if !reflect.DeepEqual(archived, page) {
		t.Fatalf("expired trial changed read access: got %+v, want %+v", archived, page)
	}
	runLookupSQL(t, "UPDATE services SET active = false WHERE id = $1", pair.serviceID)
	empty := readAgendaOptions(t, professional.request(t, http.MethodGet, path, nil))
	if empty.Services == nil || len(empty.Services) != 0 {
		t.Fatalf("expected an empty options array, got %+v", empty)
	}
}

func createAgendaOptionsService(t *testing.T, app *testApplication, name string) string {
	t.Helper()
	response := app.request(t, http.MethodPost, "/api/v1/services", map[string]any{
		"name": name, "price_cents": 2500, "duration_minutes": 45,
	})
	assertStatus(t, response, http.StatusCreated)
	var offering offeringRecord
	decodeJSON(t, response, &offering)
	return offering.ID
}

func readAgendaOptions(t *testing.T, response *http.Response) api.PublicBookingOptionsResponse {
	t.Helper()
	assertStatus(t, response, http.StatusOK)
	assertAvailabilityNoStore(t, response)
	var page api.PublicBookingOptionsResponse
	decodeJSON(t, response, &page)
	return page
}

func agendaOptionPairs(page api.PublicBookingOptionsResponse) map[string][]string {
	pairs := make(map[string][]string)
	for _, service := range page.Services {
		for _, professional := range service.Professionals {
			pairs[service.Id.String()] = append(pairs[service.Id.String()], professional.Id.String())
		}
	}
	return pairs
}
