//go:build integration

package integration_test

import (
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestOperationalAgendaShowsRegisteredPriceAndCompletionWithinScope(t *testing.T) {
	app := newTestApplication(t)
	pair := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, false)
	other := pair
	other.professionalID = createServicesProfessional(t, app, "Segunda profissional", "outra@example.test")
	client := seedLookupClient(t, pair, lookupPhone)
	start := time.Date(2027, time.February, 1, 12, 0, 0, 0, time.UTC)
	completedAt := start.Add(45 * time.Minute)
	paid, free, scheduled, colleague := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	seedLookupAppointment(t, pair, client, paid, start, "completed")
	seedLookupAppointment(t, pair, client, free, start.Add(time.Hour), "completed")
	seedLookupAppointment(t, pair, client, scheduled, start.Add(2*time.Hour), "scheduled")
	seedLookupAppointment(t, other, client, colleague, start.Add(3*time.Hour), "completed")
	runLookupSQL(t, "UPDATE appointments SET price_cents = 0 WHERE id = $1", free)
	seedRecord := func(target availabilityPair, appointment uuid.UUID, at time.Time, charged int, payment any, commission int) {
		t.Helper()
		runLookupSQL(t, insertServiceRecordFixture, target.establishmentID, appointment, target.professionalID, target.serviceID,
			charged, payment, 1250, nil, commission, at, completedAt, target.professionalID)
	}
	seedRecord(pair, paid, start, 1000, "card", 125)
	seedRecord(pair, free, start.Add(time.Hour), 0, nil, 0)
	seedRecord(other, colleague, start.Add(3*time.Hour), 1000, "cash", 125)

	professional := independentClient(t, app)
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email": "pro@" + pair.slug + ".example.test", "password": "senha-temporaria",
	}), http.StatusOK)
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/password/change", map[string]string{
		"new_password": "senha-definitiva",
	}), http.StatusNoContent)

	const path = "/api/v1/appointments?date=2027-02-01"
	type financialView struct {
		price      any
		completion any
	}
	read := func(client *testApplication) map[string]financialView {
		t.Helper()
		response := client.request(t, http.MethodGet, path, nil)
		assertStatus(t, response, http.StatusOK)
		var page struct {
			Appointments []map[string]any `json:"appointments"`
		}
		decodeJSON(t, response, &page)
		views := map[string]financialView{}
		for _, item := range page.Appointments {
			completion, present := item["completion"]
			if present && completion == nil {
				t.Fatalf("completion should be omitted instead of null: %+v", item)
			}
			views[item["id"].(string)] = financialView{item["price_cents"], completion}
		}
		return views
	}
	own := map[string]financialView{
		paid.String(): {1000.0, map[string]any{
			"charged_amount_cents": 1000.0, "payment_method": "card", "commission_amount_cents": 125.0,
			"completed_at": completedAt.Format(time.RFC3339),
		}},
		free.String(): {0.0, map[string]any{
			"charged_amount_cents": 0.0, "commission_amount_cents": 0.0, "completed_at": completedAt.Format(time.RFC3339),
		}},
		scheduled.String(): {1000.0, nil},
	}
	everything := map[string]financialView{colleague.String(): {1000.0, map[string]any{
		"charged_amount_cents": 1000.0, "payment_method": "cash", "commission_amount_cents": 125.0,
		"completed_at": completedAt.Format(time.RFC3339),
	}}}
	for id, view := range own {
		everything[id] = view
	}
	assertViews := func() {
		t.Helper()
		if got := read(professional); !reflect.DeepEqual(got, own) {
			t.Fatalf("professional agenda = %+v, want %+v", got, own)
		}
		if got := read(app); !reflect.DeepEqual(got, everything) {
			t.Fatalf("owner agenda = %+v, want %+v", got, everything)
		}
	}
	assertViews()

	assertStatus(t, app.request(t, http.MethodPatch, "/api/v1/services/"+pair.serviceID, map[string]int{"price_cents": 9000}), http.StatusOK)
	assertStatus(t, app.request(t, http.MethodPut, "/api/v1/professionals/"+pair.professionalID+"/commission",
		commissionBody("percentage", "rate_basis_points", 10_000)), http.StatusOK)
	expireAvailabilityTrialAt(t, pair, time.Now().Add(-time.Minute))
	assertViews()

	foreign := independentClient(t, app)
	registration := defaultOwnerRegistration()
	registration.Slug, registration.Email = "agenda-vizinha", "agenda-vizinha@example.test"
	registerAndConfirmOwner(t, foreign, registration)
	if got := read(foreign); len(got) != 0 {
		t.Fatalf("financial data crossed establishments: %+v", got)
	}
}
