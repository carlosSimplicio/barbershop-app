//go:build integration

package integration_test

import (
	"image/color"
	"net/http"
	"testing"
	"time"
)

type bookingOptionsResult struct {
	TimeZone string `json:"time_zone"`
	Services []struct {
		ID              string `json:"id"`
		Name            string `json:"name"`
		PriceCents      int    `json:"price_cents"`
		DurationMinutes int    `json:"duration_minutes"`
		Professionals   []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"professionals"`
	} `json:"services"`
}

func TestPublicBookingOptionsExposeOnlyActivePairsInTheEstablishment(t *testing.T) {
	app := newTestApplication(t)
	registration := defaultOwnerRegistration()
	registration.TimeZone = "America/Recife"
	pair := createAvailabilityPair(t, app, registration, 17, true)
	anonymous := independentClient(t, app)
	path := "/api/v1/public/establishments/" + pair.slug + "/booking-options"
	readOptions := func() bookingOptionsResult {
		t.Helper()
		response := anonymous.request(t, http.MethodGet, path, nil)
		assertStatus(t, response, http.StatusOK)
		assertAvailabilityNoStore(t, response)
		var result bookingOptionsResult
		decodeJSON(t, response, &result)
		if result.TimeZone != registration.TimeZone || result.Services == nil {
			t.Fatalf("invalid catalog envelope: %+v", result)
		}
		return result
	}

	setProfessionalPair(t, app, pair.professionalID, pair.serviceID, false)
	if options := readOptions(); len(options.Services) != 0 {
		t.Fatal("an inactive association exposed a service")
	}
	setProfessionalPair(t, app, pair.professionalID, pair.serviceID, true)
	extraProfessional := createServicesProfessional(t, app, "Segundo profissional", "second-pro@example.test")
	setProfessionalPair(t, app, extraProfessional, pair.serviceID, true)
	inactiveProfessional := createServicesProfessional(t, app, "Profissional inativo", "inactive-pro@example.test")
	setProfessionalPair(t, app, inactiveProfessional, pair.serviceID, true)
	deactivateManagementProfessional(t, app, inactiveProfessional)
	createOffering := func(name string) offeringRecord {
		t.Helper()
		response := app.request(t, http.MethodPost, "/api/v1/services", map[string]any{"name": name, "price_cents": 2200, "duration_minutes": 30})
		assertStatus(t, response, http.StatusCreated)
		var offering offeringRecord
		decodeJSON(t, response, &offering)
		return offering
	}
	createOffering("Serviço sem vínculo")
	inactiveService := createOffering("Serviço inativo")
	setProfessionalPair(t, app, pair.professionalID, inactiveService.ID, true)
	assertStatus(t, app.request(t, http.MethodPut, "/api/v1/services/"+inactiveService.ID+"/status", map[string]bool{"active": false}), http.StatusOK)
	peerRegistration := registration
	peerRegistration.Slug, peerRegistration.Email = "another-establishment", "peer@example.test"
	createAvailabilityPair(t, independentClient(t, app), peerRegistration, 30, true)

	options := readOptions()
	if len(options.Services) != 1 {
		t.Fatalf("catalog exposed unexpected services: %+v", options.Services)
	}
	service := options.Services[0]
	if service.ID != pair.serviceID || service.Name != "Serviço" || service.PriceCents != 1000 || service.DurationMinutes != 17 {
		t.Fatalf("unexpected service terms: %+v", service)
	}
	want := map[string]string{pair.professionalID: "Profissional", extraProfessional: "Segundo profissional"}
	for _, professional := range service.Professionals {
		if want[professional.ID] != professional.Name || professional.Name == "" {
			t.Fatalf("catalog exposed unexpected professional: %+v", professional)
		}
		delete(want, professional.ID)
	}
	if len(want) != 0 {
		t.Fatal("catalog did not expose both eligible professionals")
	}
}

func TestPublicBookingOptionsRequirePublicationAndActiveSchedule(t *testing.T) {
	now := time.Now()
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return now })
	pair := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, false)
	anonymous := independentClient(t, app)
	profilePath := "/api/v1/public/establishments/" + pair.slug
	path := profilePath + "/booking-options"
	response := anonymous.request(t, http.MethodGet, path, nil)
	assertAvailabilityNoStore(t, response)
	assertScheduleError(t, response, http.StatusNotFound, "not_found")
	logo := testLogoPNG(t, color.NRGBA{G: 50, B: 100, A: 255})
	assertStatus(t, uploadLogo(t, app, "logo.png", "image/png", logo, ""), http.StatusNoContent)
	expireAvailabilityTrialAt(t, pair, now)
	response = anonymous.request(t, http.MethodGet, path, nil)
	assertAvailabilityNoStore(t, response)
	assertScheduleError(t, response, http.StatusForbidden, "schedule_unavailable")
	assertStatus(t, anonymous.request(t, http.MethodGet, profilePath, nil), http.StatusOK)
	assertScheduleError(t, anonymous.request(t, http.MethodPost, path, nil), http.StatusUnauthorized, "authentication_required")
	assertScheduleError(t, anonymous.request(t, http.MethodGet, path+"/extra", nil), http.StatusUnauthorized, "authentication_required")
}
