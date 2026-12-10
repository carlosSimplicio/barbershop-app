//go:build integration

package integration_test

import (
	"net/http"
	"testing"
	"time"
)

func TestServiceDeactivationImpactCountsItsReservationsAndPreservesTerms(t *testing.T) {
	app := newTestApplication(t)
	pair := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, false)
	secondProfessional := pair
	secondProfessional.professionalID = createServicesProfessional(t, app, "Outra profissional", "servico-impacto@example.test")
	secondService := pair
	secondService.serviceID = createAgendaOptionsService(t, app, "Outro serviço")
	emptyService := createAgendaOptionsService(t, app, "Serviço sem reservas")
	now := time.Now().UTC()
	for _, row := range []struct {
		pair  availabilityPair
		start time.Time
		state string
	}{
		{pair, now.Add(-time.Hour), "scheduled"},
		{pair, now.Add(time.Hour), "scheduled"},
		{secondProfessional, now.Add(time.Hour), "scheduled"},
		{pair, now.Add(2 * time.Hour), "no_show"},
		{secondService, now.Add(3 * time.Hour), "scheduled"},
	} {
		seedAvailabilityAppointment(t, row.pair, row.start, row.start.Add(30*time.Minute), row.state)
	}
	path := "/api/v1/services/" + pair.serviceID
	impactPath := path + "/deactivation-impact"
	assertDeactivationImpact(t, app, impactPath, 2)
	assertDeactivationImpact(t, app, "/api/v1/services/"+emptyService+"/deactivation-impact", 0)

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
	registration.Slug, registration.Email = "foreign-offering-impact", "foreign-offering-impact@example.test"
	registerAndConfirmOwner(t, foreign, registration)
	assertScheduleError(t, foreign.request(t, http.MethodGet, impactPath, nil), http.StatusNotFound, "not_found")

	assertStatus(t, app.request(t, http.MethodPatch, path, map[string]int{"price_cents": 4500, "duration_minutes": 45}), http.StatusOK)
	assertStatus(t, app.request(t, http.MethodPut, path+"/status", map[string]bool{"active": false}), http.StatusOK)
	assertDeactivationImpact(t, app, impactPath, 2)
	var preserved int
	err := integrationPool.QueryRow(t.Context(), `SELECT count(*) FROM appointments
		WHERE establishment_id = $1 AND service_id = $2 AND state = 'scheduled' AND starts_at > $3
		  AND price_cents = 1000 AND duration_minutes = 30`, pair.establishmentID, pair.serviceID, now).Scan(&preserved)
	if err != nil || preserved != 2 {
		t.Fatalf("deactivation changed reservation snapshots: count=%d err=%v", preserved, err)
	}
	expireAvailabilityTrialAt(t, pair, time.Now().Add(-time.Minute))
	assertDeactivationImpact(t, app, impactPath, 2)
}
