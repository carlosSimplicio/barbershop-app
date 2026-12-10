//go:build integration

package integration_test

import (
	"net/http"
	"testing"
	"time"
)

func TestProfessionalDeactivationImpactCountsOnlyFutureScheduledReservations(t *testing.T) {
	app := newTestApplication(t)
	pair := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, false)
	other := pair
	other.professionalID = createServicesProfessional(t, app, "Outro profissional", "outro-impacto@example.test")
	idle := createServicesProfessional(t, app, "Sem reservas", "sem-impacto@example.test")
	now := time.Now().UTC()
	for _, row := range []struct {
		pair  availabilityPair
		start time.Time
		state string
	}{
		{pair, now.Add(-time.Hour), "scheduled"},
		{pair, now.Add(time.Hour), "scheduled"},
		{pair, now.Add(2 * time.Hour), "scheduled"},
		{pair, now.Add(3 * time.Hour), "canceled"},
		{other, now.Add(time.Hour), "scheduled"},
	} {
		seedAvailabilityAppointment(t, row.pair, row.start, row.start.Add(30*time.Minute), row.state)
	}
	professionalPath := "/api/v1/professionals/" + pair.professionalID
	impactPath := professionalPath + "/deactivation-impact"
	assertDeactivationImpact(t, app, impactPath, 2)
	assertDeactivationImpact(t, app, "/api/v1/professionals/"+idle+"/deactivation-impact", 0)

	staff := independentClient(t, app)
	assertStatus(t, staff.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email": "pro@" + pair.slug + ".example.test", "password": "senha-temporaria",
	}), http.StatusOK)
	assertStatus(t, staff.request(t, http.MethodPost, "/api/v1/auth/password/change", map[string]string{
		"new_password": "senha-definitiva",
	}), http.StatusNoContent)
	assertScheduleError(t, staff.request(t, http.MethodGet, impactPath, nil), http.StatusForbidden, "forbidden")
	foreign := independentClient(t, app)
	registration := defaultOwnerRegistration()
	registration.Slug, registration.Email = "foreign-pro-impact", "foreign-pro-impact@example.test"
	registerAndConfirmOwner(t, foreign, registration)
	assertScheduleError(t, foreign.request(t, http.MethodGet, impactPath, nil), http.StatusNotFound, "professional_not_found")

	assertStatus(t, app.request(t, http.MethodPost, professionalPath+"/deactivation", nil), http.StatusOK)
	assertStatus(t, staff.request(t, http.MethodGet, "/api/v1/auth/me", nil), http.StatusUnauthorized)
	assertDeactivationImpact(t, app, impactPath, 2)
	expireAvailabilityTrialAt(t, pair, time.Now().Add(-time.Minute))
	assertDeactivationImpact(t, app, impactPath, 2)
}

func assertDeactivationImpact(t *testing.T, app *testApplication, path string, expected int64) {
	t.Helper()
	response := app.request(t, http.MethodGet, path, nil)
	assertStatus(t, response, http.StatusOK)
	assertAvailabilityNoStore(t, response)
	var impact struct {
		AffectedCount *int64 `json:"affected_count"`
	}
	decodeJSON(t, response, &impact)
	if impact.AffectedCount == nil || *impact.AffectedCount != expected {
		t.Fatalf("expected %d future reservations, got %+v", expected, impact)
	}
}
