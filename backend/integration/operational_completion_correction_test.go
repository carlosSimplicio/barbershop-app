//go:build integration

package integration_test

import (
	"context"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
)

const completionCorrectionReason = "Valor conferido no caixa"

func completionCorrectionPath(id uuid.UUID) string {
	return operationalBookingPath + "/" + id.String() + "/completion-correction"
}

func completionCorrectionInput(version string, charged int, method string) map[string]any {
	input := map[string]any{"version": version, "charged_amount_cents": charged, "reason": " " + completionCorrectionReason + " "}
	if method != "" {
		input["payment_method"] = method
	}
	return input
}

// newCompletedFixture completes the reservation as its owner, at 1000 cents by pix under the given commission.
func newCompletedFixture(t *testing.T, commission map[string]any) (publicCancellationFixture, time.Time) {
	t.Helper()
	fixture := newPublicCancellationFixture(t)
	at := fixture.now.Add(time.Hour)
	fixture.clock.Store(at.Unix())
	assertStatus(t, fixture.owner.request(t, http.MethodPut, "/api/v1/professionals/"+fixture.pair.professionalID+"/commission", commission), http.StatusOK)
	readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, completionPath(fixture.appointmentID), completionInput("0", "pix")))
	return fixture, at
}

func assertAppointmentVersion(t *testing.T, appointment uuid.UUID, state string, version int64) {
	t.Helper()
	var gotState string
	var gotVersion int64
	err := integrationPool.QueryRow(t.Context(), "SELECT state, schedule_version FROM appointments WHERE id = $1", appointment).Scan(&gotState, &gotVersion)
	if err != nil || gotState != state || gotVersion != version {
		t.Fatalf("appointment = %s at %d, want %s at %d, err=%v", gotState, gotVersion, state, version, err)
	}
}

func assertCorrectionCount(t *testing.T, appointment uuid.UUID, expected int) {
	t.Helper()
	var count int
	err := integrationPool.QueryRow(t.Context(), "SELECT count(*) FROM service_record_corrections WHERE appointment_id = $1", appointment).Scan(&count)
	if err != nil || count != expected {
		t.Fatalf("corrections = %d, want %d, err=%v", count, expected, err)
	}
}

func TestCompletionCorrectionRecalculatesWithTheRecordedRule(t *testing.T) {
	for _, test := range []struct {
		name            string
		rule            map[string]any
		charged         int
		method          string
		commission      int32
		restored, again int32
	}{
		{"percentage", commissionBody("percentage", "rate_basis_points", 1255), 500, "card", 63, 2000, 251},
		{"fixed", commissionBody("fixed", "amount_cents", 350), 200, "pix", 200, 2000, 350},
		{"free", commissionBody("fixed", "amount_cents", 350), 0, "", 0, 1000, 350},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture, completedAt := newCompletedFixture(t, test.rule)
			path := completionCorrectionPath(fixture.appointmentID)
			assertStatus(t, fixture.owner.request(t, http.MethodPut, "/api/v1/professionals/"+fixture.pair.professionalID+"/commission",
				commissionBody("percentage", "rate_basis_points", 10_000)), http.StatusOK)
			correctedAt := completedAt.Add(24 * time.Hour)
			fixture.clock.Store(correctedAt.Unix())

			input := completionCorrectionInput("1", test.charged, test.method)
			corrected := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, input))
			// Revenue stays on the original completion instant.
			assertCompletion(t, corrected, int32(test.charged), test.commission, test.method, completedAt)
			if corrected.Appointment.Version != "2" || corrected.Appointment.PriceCents != 1000 {
				t.Fatalf("unexpected corrected appointment: %+v", corrected)
			}
			if replay := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, input)); !reflect.DeepEqual(corrected, replay) {
				t.Fatalf("unexpected replay: %+v", replay)
			}
			assertCorrectionCount(t, fixture.appointmentID, 1)

			var reason, previousMethod, role string
			var previousCharged, previousVersion, newCharged, newCommission int
			var at time.Time
			err := integrationPool.QueryRow(t.Context(), `SELECT c.reason, c.previous_payment_method, u.role, c.previous_charged_amount_cents,
				c.previous_schedule_version, c.new_charged_amount_cents, c.new_commission_amount_cents, c.corrected_at
				FROM service_record_corrections c JOIN users u ON u.id = c.corrected_by WHERE c.appointment_id = $1`, fixture.appointmentID).
				Scan(&reason, &previousMethod, &role, &previousCharged, &previousVersion, &newCharged, &newCommission, &at)
			if err != nil || reason != completionCorrectionReason || previousMethod != "pix" || role != "owner" || previousCharged != 1000 ||
				previousVersion != 1 || newCharged != test.charged || newCommission != int(test.commission) || !at.Equal(correctedAt) {
				t.Fatalf("unexpected audit: %q %s %s %d %d %d %d %s err=%v", reason, previousMethod, role, previousCharged, previousVersion, newCharged, newCommission, at, err)
			}

			again := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, completionCorrectionInput("2", int(test.restored), "cash")))
			assertCompletion(t, again, test.restored, test.again, "cash", completedAt)
			assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, input), http.StatusConflict, "appointment_changed")
			unchanged := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, completionCorrectionInput("3", int(test.restored), "cash")))
			if !reflect.DeepEqual(again, unchanged) {
				t.Fatalf("an unchanged receipt produced a new version: %+v", unchanged)
			}
			assertCorrectionCount(t, fixture.appointmentID, 2)
		})
	}
}

func TestCompletionCorrectionEnforcesScopeAndReceipt(t *testing.T) {
	fixture := newPublicCancellationFixture(t)
	path := completionCorrectionPath(fixture.appointmentID)
	input := completionCorrectionInput("0", 500, "pix")
	professional := agendaProfessional(t, fixture.owner, "pro@"+fixture.pair.slug+".example.test")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, input), http.StatusConflict, "appointment_changed")
	fixture.clock.Store(fixture.now.Add(time.Hour).Unix())
	readAgendaStateUpdate(t, professional.request(t, http.MethodPost, completionPath(fixture.appointmentID), completionInput("0", "pix")))
	input["version"] = "1"

	assertScheduleError(t, professional.request(t, http.MethodPost, path, input), http.StatusForbidden, "forbidden")
	foreign := independentClient(t, fixture.owner)
	registration := defaultOwnerRegistration()
	registration.Slug, registration.Email = "correcao-vizinha", "correcao-vizinha@example.test"
	registerAndConfirmOwner(t, foreign, registration)
	includeAvailabilityTrialTime(t, availabilityPair{establishmentID: authenticatedEstablishmentID(t, foreign)}, fixture.now.Add(time.Hour))
	assertScheduleError(t, foreign.request(t, http.MethodPost, path, input), http.StatusNotFound, "appointment_not_found")
	withoutCSRF := operationalBookingRequest(t, t.Context(), fixture.publicBookingFixture, input)
	withoutCSRF.URL.Path = path
	withoutCSRF.Header.Del("X-CSRF-Token")
	response, err := fixture.owner.client.Do(withoutCSRF)
	if err != nil {
		t.Fatal(err)
	}
	assertScheduleError(t, response, http.StatusForbidden, "csrf_failed")

	for name, change := range map[string]func(map[string]any){
		"blank reason":           func(body map[string]any) { body["reason"] = "  " },
		"missing reason":         func(body map[string]any) { delete(body, "reason") },
		"missing amount":         func(body map[string]any) { delete(body, "charged_amount_cents") },
		"null amount":            func(body map[string]any) { body["charged_amount_cents"] = nil },
		"negative amount":        func(body map[string]any) { body["charged_amount_cents"] = -1 },
		"amount above the limit": func(body map[string]any) { body["charged_amount_cents"] = 10_000_000 },
		"charged without method": func(body map[string]any) { delete(body, "payment_method") },
		"unknown method":         func(body map[string]any) { body["payment_method"] = "check" },
		"free with method":       func(body map[string]any) { body["charged_amount_cents"] = 0 },
		"unknown field":          func(body map[string]any) { body["commission_amount_cents"] = 1 },
	} {
		t.Run(name, func(t *testing.T) {
			body := completionCorrectionInput("1", 500, "pix")
			change(body)
			assertStatus(t, fixture.owner.request(t, http.MethodPost, path, body), http.StatusBadRequest)
		})
	}
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, completionCorrectionInput("0", 500, "pix")), http.StatusConflict, "appointment_changed")
	assertAppointmentVersion(t, fixture.appointmentID, "completed", 1)
	assertCorrectionCount(t, fixture.appointmentID, 0)
	expireAvailabilityTrialAt(t, fixture.pair, fixture.now)
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, input), http.StatusForbidden, "read_only")
}

func TestCompletionCorrectionFailureKeepsTheOriginalReceipt(t *testing.T) {
	fixture, completedAt := newCompletedFixture(t, commissionBody("percentage", "rate_basis_points", 1000))
	runLookupSQL(t, "ALTER TABLE service_record_corrections ADD CONSTRAINT refuse_test_correction CHECK (false) NOT VALID")
	t.Cleanup(func() {
		if _, err := integrationPool.Exec(context.Background(), "ALTER TABLE service_record_corrections DROP CONSTRAINT IF EXISTS refuse_test_correction"); err != nil {
			t.Error(err)
		}
	})
	path, input := completionCorrectionPath(fixture.appointmentID), completionCorrectionInput("1", 500, "cash")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, input), http.StatusInternalServerError, "internal_error")
	assertAppointmentVersion(t, fixture.appointmentID, "completed", 1)
	replay := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, completionPath(fixture.appointmentID), completionInput("0", "pix")))
	assertCompletion(t, replay, 1000, 100, "pix", completedAt)
	runLookupSQL(t, "ALTER TABLE service_record_corrections DROP CONSTRAINT refuse_test_correction")
	corrected := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, input))
	assertCompletion(t, corrected, 500, 50, "cash", completedAt)
}
