//go:build integration

package integration_test

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestOperationalHistoryPaginatesPublicAndStaffActionsWithinCurrentScope(t *testing.T) {
	fixture := newPublicReschedulingFixture(t)
	path := operationalBookingPath + "/" + fixture.appointmentID + "/history"
	read := func(app *testApplication, offset int) map[string]any {
		t.Helper()
		return readOperationalHistory(t, app, path+"?limit=1&offset="+strconv.Itoa(offset))
	}
	if empty := read(fixture.owner, 0); empty["time_zone"] != saoPauloScheduleZone || len(empty["items"].([]any)) != 0 {
		t.Fatalf("unexpected empty history: %+v", empty)
	}
	firstStart := fixture.now.Add(45 * time.Minute)
	assertStatus(t, fixture.postRescheduling(t, fixture.confirmationInput(t, firstStart)), http.StatusOK)
	fixture.clock.Store(fixture.now.Add(time.Minute).Unix())
	secondStart := fixture.now.Add(90 * time.Minute)
	readOperationalReschedule(t, fixture.owner.request(t, http.MethodPost, operationalReschedulePath(fixture.appointmentID), operationalRescheduleInput(fixture, secondStart, "1")))
	fixture.clock.Store(fixture.now.Add(2 * time.Minute).Unix())
	readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, operationalCancellationPath(uuid.MustParse(fixture.appointmentID)), map[string]string{
		"version": "2", "reason": "Pedido confirmado",
	}))
	professional := independentClient(t, fixture.owner)
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email": "pro@" + fixture.pair.slug + ".example.test", "password": "senha-temporaria",
	}), http.StatusOK)
	assertScheduleError(t, professional.request(t, http.MethodGet, path, nil), http.StatusForbidden, "password_change_required")
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/password/change", map[string]string{
		"new_password": "senha-definitiva",
	}), http.StatusNoContent)
	otherEmail := "outra-agenda-historico@example.test"
	createServicesProfessional(t, fixture.owner, "Outra profissional", otherEmail)
	otherProfessional := independentClient(t, fixture.owner)
	assertStatus(t, otherProfessional.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email": otherEmail, "password": "senha-temporaria",
	}), http.StatusOK)
	assertStatus(t, otherProfessional.request(t, http.MethodPost, "/api/v1/auth/password/change", map[string]string{
		"new_password": "senha-definitiva",
	}), http.StatusNoContent)
	assertScheduleError(t, otherProfessional.request(t, http.MethodGet, path, nil), http.StatusNotFound, "appointment_not_found")
	expireAvailabilityTrialAt(t, fixture.pair, time.Now().Add(-time.Minute))
	for offset, expected := range []struct {
		kind, source string
		at           time.Time
	}{
		{"state_change", "staff", fixture.now.Add(2 * time.Minute)},
		{"rescheduling", "staff", fixture.now.Add(time.Minute)},
		{"rescheduling", "client", fixture.now},
	} {
		page := read(professional, offset)
		if page["has_more"] != (offset < 2) || page["offset"] != float64(offset) || len(page["items"].([]any)) != 1 {
			t.Fatalf("unexpected page at %d: %+v", offset, page)
		}
		entry := page["items"].([]any)[0].(map[string]any)
		actor := entry["actor"].(map[string]any)
		if entry["kind"] != expected.kind || actor["source"] != expected.source || entry["changed_at"] != expected.at.Format(time.RFC3339) {
			t.Fatalf("unexpected history entry: %+v", entry)
		}
		if actor["email"] != nil || actor["phone"] != nil || entry["operation_key"] != nil || (expected.source == "staff" && actor["role"] != "owner") {
			t.Fatalf("unexpected history actor or metadata: %+v", entry)
		}
		if offset == 0 && (entry["previous_state"] != "scheduled" || entry["new_state"] != "canceled" || entry["reason"] != "Pedido confirmado") {
			t.Fatalf("missing audited state transition: %+v", entry)
		}
		if offset == 1 {
			before, after := entry["before"].(map[string]any), entry["after"].(map[string]any)
			if before["starts_at"] != firstStart.Format(time.RFC3339) || after["starts_at"] != secondStart.Format(time.RFC3339) ||
				after["duration_minutes"] != float64(30) || before["price_cents"] != float64(1000) || after["service_name"] != "Serviço" || before["professional_name"] != "Profissional" {
				t.Fatalf("missing interval or terms in revision: %+v", entry)
			}
		}
	}
	assertStatus(t, fixture.owner.request(t, http.MethodGet, path+"?limit=0", nil), http.StatusBadRequest)
	foreign := independentClient(t, fixture.owner)
	registration := defaultOwnerRegistration()
	registration.Slug, registration.Email = "foreign-history", "foreign-history@example.test"
	registerAndConfirmOwner(t, foreign, registration)
	assertScheduleError(t, foreign.request(t, http.MethodGet, path, nil), http.StatusNotFound, "appointment_not_found")
}

func TestOperationalHistoryIdentifiesBlockCancellation(t *testing.T) {
	app := newTestApplication(t)
	pair := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, true)
	input := scheduleBlockInput(t, saoPauloScheduleZone)
	start, err := time.Parse(time.RFC3339, input["starts_at"].(string))
	if err != nil {
		t.Fatal(err)
	}
	id := seedBlockImpactAppointment(t, pair, start.Add(time.Hour))
	path := scheduleBlocksPath(pair.professionalID)
	impact := readBlockImpact(t, app.request(t, http.MethodPost, path, input), 1)
	input["impact_confirmation"] = blockImpactConfirmation(impact, "cancel_all", "Ajuste de bloqueio")
	decodeScheduleBlock(t, app.request(t, http.MethodPost, path, input), http.StatusCreated)
	history := readOperationalHistory(t, app, operationalBookingPath+"/"+id.String()+"/history")
	entry := history["items"].([]any)[0].(map[string]any)
	actor := entry["actor"].(map[string]any)
	if actor["source"] != "block" || actor["role"] != "owner" || entry["reason"] != "Ajuste de bloqueio" || entry["new_state"] != "canceled" {
		t.Fatalf("block cancellation did not preserve its origin: %+v", entry)
	}
}

func readOperationalHistory(t *testing.T, app *testApplication, path string) map[string]any {
	t.Helper()
	response := app.request(t, http.MethodGet, path, nil)
	assertStatus(t, response, http.StatusOK)
	assertAvailabilityNoStore(t, response)
	var result map[string]any
	decodeJSON(t, response, &result)
	return result
}
