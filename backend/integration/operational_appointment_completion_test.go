//go:build integration

package integration_test

import (
	"context"
	"net/http"
	"reflect"
	"testing"
	"time"

	api "barbershop-app/backend/openapi/generated"

	"github.com/google/uuid"
)

func completionPath(id uuid.UUID) string {
	return operationalBookingPath + "/" + id.String() + "/completion"
}

func completionInput(version, method string) map[string]string {
	return map[string]string{"version": version, "payment_method": method}
}

func agendaProfessional(t *testing.T, owner *testApplication, email string) *testApplication {
	t.Helper()
	professional := independentClient(t, owner)
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email": email, "password": "senha-temporaria",
	}), http.StatusOK)
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/password/change", map[string]string{
		"new_password": "senha-definitiva",
	}), http.StatusNoContent)
	return professional
}

func assertServiceRecordCount(t *testing.T, appointment uuid.UUID, expected int) {
	t.Helper()
	var count int
	err := integrationPool.QueryRow(t.Context(), "SELECT count(*) FROM service_records WHERE appointment_id = $1", appointment).Scan(&count)
	if err != nil || count != expected {
		t.Fatalf("service records = %d, want %d, err=%v", count, expected, err)
	}
}

func assertCompletion(t *testing.T, confirmed operationalBookingConfirmation, charged, commission int32, method string, at time.Time) {
	t.Helper()
	completion := confirmed.Appointment.Completion
	if confirmed.Appointment.State != "completed" || completion == nil || completion.ChargedAmountCents != charged ||
		completion.CommissionAmountCents != commission || !completion.CompletedAt.Equal(at) ||
		(completion.PaymentMethod == nil) != (method == "") ||
		(completion.PaymentMethod != nil && string(*completion.PaymentMethod) != method) {
		t.Fatalf("unexpected completion: %+v / %+v", confirmed.Appointment, completion)
	}
}

func TestOperationalCompletionRecordsPaymentRevenueAndCommissionTogether(t *testing.T) {
	fixture := newPublicCancellationFixture(t)
	start := fixture.now.Add(15 * time.Minute)
	path, input := completionPath(fixture.appointmentID), completionInput("0", "pix")
	professional := agendaProfessional(t, fixture.owner, "pro@"+fixture.pair.slug+".example.test")
	createServicesProfessional(t, fixture.owner, "Outra profissional", "outra-conclusao@example.test")
	other := agendaProfessional(t, fixture.owner, "outra-conclusao@example.test")
	assertStatus(t, fixture.owner.request(t, http.MethodPut, "/api/v1/professionals/"+fixture.pair.professionalID+"/commission",
		commissionBody("percentage", "rate_basis_points", 1255)), http.StatusOK)

	fixture.clock.Store(start.Add(-time.Second).Unix())
	assertScheduleError(t, professional.request(t, http.MethodPost, path, input), http.StatusConflict, "appointment_not_started")
	assertScheduleError(t, professional.request(t, http.MethodPost, path, completionInput("0", "check")), http.StatusBadRequest, "validation_failed")
	fixture.clock.Store(start.Unix())
	foreign := independentClient(t, fixture.owner)
	registration := defaultOwnerRegistration()
	registration.Slug, registration.Email = "conclusao-vizinha", "conclusao-vizinha@example.test"
	registerAndConfirmOwner(t, foreign, registration)
	includeAvailabilityTrialTime(t, availabilityPair{establishmentID: authenticatedEstablishmentID(t, foreign)}, start)
	assertScheduleError(t, foreign.request(t, http.MethodPost, path, input), http.StatusNotFound, "appointment_not_found")
	assertScheduleError(t, other.request(t, http.MethodPost, path, input), http.StatusNotFound, "appointment_not_found")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, completionPath(uuid.New()), input), http.StatusNotFound, "appointment_not_found")
	withoutCSRF := operationalBookingRequest(t, t.Context(), fixture.publicBookingFixture, map[string]any{"version": "0", "payment_method": "pix"})
	withoutCSRF.URL.Path = path
	withoutCSRF.Header.Del("X-CSRF-Token")
	response, err := fixture.owner.client.Do(withoutCSRF)
	if err != nil {
		t.Fatal(err)
	}
	assertScheduleError(t, response, http.StatusForbidden, "csrf_failed")
	for _, refused := range []map[string]any{
		{"version": "0"},
		{"version": "0", "payment_method": nil},
		{"version": "0", "payment_method": "check"},
		{"version": "0", "payment_method": 1},
		{"version": "0", "payment_method": "pix", "price_cents": 500},
		{"payment_method": "pix"},
	} {
		assertStatus(t, professional.request(t, http.MethodPost, path, refused), http.StatusBadRequest)
	}
	// Even the registered price is refused, because only the owner decides the amount.
	assertScheduleError(t, professional.request(t, http.MethodPost, path, map[string]any{
		"version": "0", "payment_method": "pix", "charged_amount_cents": 1000,
	}), http.StatusForbidden, "forbidden")
	assertBlockImpactAppointment(t, fixture.appointmentID, "scheduled", 0)
	assertServiceRecordCount(t, fixture.appointmentID, 0)

	first := readAgendaStateUpdate(t, professional.request(t, http.MethodPost, path, input))
	fixture.clock.Store(start.Add(time.Hour).Unix())
	replay := readAgendaStateUpdate(t, professional.request(t, http.MethodPost, path, input))
	// 12.55% of 1000 cents is 125.5 cents.
	assertCompletion(t, first, 1000, 126, "pix", start)
	if !reflect.DeepEqual(first, replay) || first.Appointment.Version != "1" || first.Appointment.PriceCents != 1000 {
		t.Fatalf("unexpected completion or replay: %+v / %+v", first, replay)
	}
	assertScheduleError(t, professional.request(t, http.MethodPost, path, completionInput("0", "card")), http.StatusConflict, "appointment_changed")
	assertScheduleError(t, professional.request(t, http.MethodPost, path, completionInput("0", "check")), http.StatusBadRequest, "validation_failed")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, input), http.StatusConflict, "appointment_changed")
	assertScheduleError(t, professional.request(t, http.MethodPost, path, completionInput("1", "pix")), http.StatusConflict, "appointment_changed")

	correction := operationalCorrectionPath(fixture.appointmentID)
	assertScheduleError(t, professional.request(t, http.MethodPost, correction, correctionInput("1", "canceled")), http.StatusForbidden, "forbidden")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, correction, correctionInput("1", "scheduled")), http.StatusConflict, "slot_unavailable")
	assertBlockImpactAppointment(t, fixture.appointmentID, "completed", 1)
	assertServiceRecordCount(t, fixture.appointmentID, 1)

	var rate, charged, commission int
	var actor string
	var occurred, completed time.Time
	err = integrationPool.QueryRow(t.Context(), `SELECT commission_rate_basis_points, charged_amount_cents, commission_amount_cents,
		completed_by::text, occurred_at, completed_at FROM service_records WHERE appointment_id = $1`, fixture.appointmentID).
		Scan(&rate, &charged, &commission, &actor, &occurred, &completed)
	if err != nil || rate != 1255 || charged != 1000 || commission != 126 || actor != fixture.pair.professionalID ||
		!occurred.Equal(start) || !completed.Equal(start) {
		t.Fatalf("unexpected record: rate=%d charged=%d commission=%d actor=%s occurred=%s completed=%s err=%v", rate, charged, commission, actor, occurred, completed, err)
	}

	assertStatus(t, fixture.owner.request(t, http.MethodPatch, "/api/v1/services/"+fixture.pair.serviceID, map[string]int{"price_cents": 9000}), http.StatusOK)
	assertStatus(t, fixture.owner.request(t, http.MethodPut, "/api/v1/professionals/"+fixture.pair.professionalID+"/commission",
		commissionBody("percentage", "rate_basis_points", 10_000)), http.StatusOK)
	if later := readAgendaStateUpdate(t, professional.request(t, http.MethodPost, path, input)); !reflect.DeepEqual(first, later) {
		t.Fatalf("catalog changes rewrote the completion: %+v", later)
	}
	history := readOperationalHistory(t, professional, operationalBookingPath+"/"+fixture.appointmentID.String()+"/history")
	items := history["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("unexpected history: %+v", history)
	}
	entry := items[0].(map[string]any)
	if _, justified := entry["reason"]; entry["kind"] != "state_change" || entry["previous_state"] != "scheduled" || entry["new_state"] != "completed" || justified {
		t.Fatalf("unexpected completion history: %+v", entry)
	}

	expireAvailabilityTrialAt(t, fixture.pair, start)
	assertScheduleError(t, professional.request(t, http.MethodPost, path, input), http.StatusForbidden, "read_only")
}

func TestOperationalCompletionAppliesTheCommissionInForce(t *testing.T) {
	for _, test := range []struct {
		name       string
		specific   map[string]any
		removed    bool
		price      int
		method     string
		commission int32
	}{
		{"default rule", nil, false, 1000, "card", 100},
		{"specific rule", commissionBody("fixed", "amount_cents", 350), false, 1000, "cash", 350},
		{"explicit zero", commissionBody("percentage", "rate_basis_points", 0), false, 1000, "pix", 0},
		{"fixed rule above the price", commissionBody("fixed", "amount_cents", 5000), false, 1000, "pix", 1000},
		{"specific rule of a removed association", commissionBody("fixed", "amount_cents", 350), true, 1000, "pix", 350},
		{"default rule of a removed association", nil, true, 1000, "pix", 100},
		{"free service", commissionBody("fixed", "amount_cents", 350), false, 0, "", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newPublicCancellationFixture(t)
			at := fixture.now.Add(time.Hour)
			fixture.clock.Store(at.Unix())
			assertStatus(t, fixture.owner.request(t, http.MethodPut, "/api/v1/professionals/"+fixture.pair.professionalID+"/commission",
				commissionBody("percentage", "rate_basis_points", 1000)), http.StatusOK)
			if test.specific != nil {
				assertStatus(t, fixture.owner.request(t, http.MethodPut,
					serviceCommissionPath(fixture.pair.professionalID, fixture.pair.serviceID), test.specific), http.StatusOK)
			}
			if test.removed {
				setProfessionalPair(t, fixture.owner, fixture.pair.professionalID, fixture.pair.serviceID, false)
				assertStatus(t, fixture.owner.request(t, http.MethodPut, "/api/v1/services/"+fixture.pair.serviceID+"/status",
					map[string]bool{"active": false}), http.StatusOK)
				assertStatus(t, fixture.owner.request(t, http.MethodPost, "/api/v1/professionals/"+fixture.pair.professionalID+"/deactivation", nil), http.StatusOK)
			}
			runLookupSQL(t, "UPDATE appointments SET price_cents = $2 WHERE id = $1", fixture.appointmentID, test.price)
			input := completionInput("0", test.method)
			if test.method == "" {
				assertScheduleError(t, fixture.owner.request(t, http.MethodPost, completionPath(fixture.appointmentID), completionInput("0", "pix")),
					http.StatusBadRequest, "validation_failed")
				delete(input, "payment_method")
			}
			confirmed := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, completionPath(fixture.appointmentID), input))
			assertCompletion(t, confirmed, int32(test.price), test.commission, test.method, at)
			replay := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, completionPath(fixture.appointmentID), input))
			if !reflect.DeepEqual(confirmed, replay) {
				t.Fatalf("unexpected replay: %+v / %+v", confirmed, replay)
			}
		})
	}
}

func TestOperationalCompletionAcceptsTheAmountAdjustedByTheOwner(t *testing.T) {
	for _, test := range []struct {
		name              string
		price, charged    int
		rule              map[string]any
		method, wrong     string
		commission, other int32
	}{
		{"discount", 1000, 750, commissionBody("percentage", "rate_basis_points", 1000), "pix", "", 75, 1000},
		{"surcharge", 1000, 1500, commissionBody("percentage", "rate_basis_points", 1000), "card", "", 150, 1000},
		{"fixed commission above the discount", 1000, 300, commissionBody("fixed", "amount_cents", 350), "cash", "", 300, 301},
		{"charged to free", 1000, 0, commissionBody("fixed", "amount_cents", 350), "", "pix", 0, 1},
		{"free to charged", 0, 9_999_999, commissionBody("percentage", "rate_basis_points", 1000), "pix", "", 1_000_000, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newPublicCancellationFixture(t)
			at := fixture.now.Add(time.Hour)
			fixture.clock.Store(at.Unix())
			path := completionPath(fixture.appointmentID)
			assertStatus(t, fixture.owner.request(t, http.MethodPut, "/api/v1/professionals/"+fixture.pair.professionalID+"/commission", test.rule), http.StatusOK)
			runLookupSQL(t, "UPDATE appointments SET price_cents = $2 WHERE id = $1", fixture.appointmentID, test.price)
			body := func(charged any, method string) map[string]any {
				input := map[string]any{"version": "0", "charged_amount_cents": charged}
				if method != "" {
					input["payment_method"] = method
				}
				return input
			}
			for _, invalid := range []any{nil, -1, 10_000_000, 10.5, "750", int64(1) << 40} {
				assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, body(invalid, "pix")), http.StatusBadRequest, "validation_failed")
			}
			assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, body(test.charged, test.wrong)), http.StatusBadRequest, "validation_failed")
			assertServiceRecordCount(t, fixture.appointmentID, 0)

			confirmed := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, body(test.charged, test.method)))
			assertCompletion(t, confirmed, int32(test.charged), test.commission, test.method, at)
			if confirmed.Appointment.PriceCents != int32(test.price) || confirmed.Terms.PriceCents != int32(test.price) {
				t.Fatalf("the adjustment rewrote the registered price: %+v", confirmed)
			}
			if replay := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, body(test.charged, test.method))); !reflect.DeepEqual(confirmed, replay) {
				t.Fatalf("unexpected replay: %+v / %+v", confirmed, replay)
			}
			assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, body(test.other, "pix")), http.StatusConflict, "appointment_changed")
			assertServiceRecordCount(t, fixture.appointmentID, 1)
		})
	}
}

func TestOperationalCompletionRefusesOtherFinalStates(t *testing.T) {
	for _, test := range []struct {
		action, state string
		body          map[string]string
	}{
		{"no-show", "no_show", map[string]string{"version": "0"}},
		{"cancellation", "canceled", map[string]string{"version": "0", "reason": "Solicitação registrada"}},
	} {
		t.Run(test.state, func(t *testing.T) {
			fixture := newPublicCancellationFixture(t)
			fixture.clock.Store(fixture.now.Add(time.Hour).Unix())
			readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost,
				operationalBookingPath+"/"+fixture.appointmentID.String()+"/"+test.action, test.body))
			assertScheduleError(t, fixture.owner.request(t, http.MethodPost, completionPath(fixture.appointmentID), completionInput("1", "pix")),
				http.StatusConflict, "appointment_changed")
			assertBlockImpactAppointment(t, fixture.appointmentID, test.state, 1)
			assertServiceRecordCount(t, fixture.appointmentID, 0)
		})
	}
}

func TestOperationalCompletionKeepsTheCommissionEffectiveAtItsRecordedTime(t *testing.T) {
	for _, specific := range []bool{false, true} {
		name := "default commission"
		if specific {
			name = "service commission"
		}
		t.Run(name, func(t *testing.T) {
			fixture := newPublicCancellationFixture(t)
			at := fixture.now.Add(time.Hour)
			fixture.clock.Store(at.Unix())
			commissionPath := "/api/v1/professionals/" + fixture.pair.professionalID + "/commission"
			if specific {
				commissionPath = serviceCommissionPath(fixture.pair.professionalID, fixture.pair.serviceID)
			}
			assertStatus(t, fixture.owner.request(t, http.MethodPut, commissionPath,
				commissionBody("percentage", "rate_basis_points", 1000)), http.StatusOK)

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			gate, err := integrationPool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer gate.Rollback(context.Background())
			if _, err := gate.Exec(ctx, "LOCK TABLE appointment_state_changes IN SHARE MODE"); err != nil {
				t.Fatal(err)
			}
			completion := operationalBookingRequest(t, ctx, fixture.publicBookingFixture, map[string]any{"version": "0", "payment_method": "pix"})
			completion.URL.Path = completionPath(fixture.appointmentID)
			pendingCompletion := startScheduleRequest(fixture.owner.client, completion)
			waitForBlockedDatabaseQuery(t, ctx, "ApplyAgendaStateChange")

			fixture.clock.Store(at.Add(time.Minute).Unix())
			update := operationalBookingRequest(t, ctx, fixture.publicBookingFixture,
				commissionBody("percentage", "rate_basis_points", 2000))
			update.Method, update.URL.Path = http.MethodPut, commissionPath
			pendingUpdate := startScheduleRequest(fixture.owner.client, update)
			waitForBlockedDatabaseQuery(t, ctx, "LockProfessionalUser")
			if err := gate.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			confirmed := readAgendaStateUpdate(t, finishScheduleRequest(t, ctx, pendingCompletion))
			assertCompletion(t, confirmed, 1000, 100, "pix", at)
			assertStatus(t, finishScheduleRequest(t, ctx, pendingUpdate), http.StatusOK)
		})
	}
}

func TestOperationalCompletionFailureLeavesTheAppointmentScheduled(t *testing.T) {
	fixture := newPublicCancellationFixture(t)
	fixture.clock.Store(fixture.now.Add(time.Hour).Unix())
	runLookupSQL(t, `CREATE FUNCTION refuse_service_record() RETURNS trigger LANGUAGE plpgsql AS
		$$ BEGIN RAISE EXCEPTION 'refused for the test'; END; $$`)
	runLookupSQL(t, `CREATE TRIGGER refuse_service_record BEFORE INSERT ON service_records
		FOR EACH ROW EXECUTE FUNCTION refuse_service_record()`)
	t.Cleanup(func() {
		if _, err := integrationPool.Exec(context.Background(), `DROP TRIGGER IF EXISTS refuse_service_record ON service_records`); err != nil {
			t.Error(err)
		}
		if _, err := integrationPool.Exec(context.Background(), `DROP FUNCTION IF EXISTS refuse_service_record()`); err != nil {
			t.Error(err)
		}
	})
	path, input := completionPath(fixture.appointmentID), completionInput("0", "pix")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, input), http.StatusInternalServerError, "internal_error")
	assertBlockImpactAppointment(t, fixture.appointmentID, "scheduled", 0)
	assertServiceRecordCount(t, fixture.appointmentID, 0)
	runLookupSQL(t, `DROP TRIGGER refuse_service_record ON service_records`)
	confirmed := readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, input))
	if confirmed.Appointment.State != api.OperationalAgendaAppointmentStateCompleted || confirmed.Appointment.Version != "1" {
		t.Fatalf("the failed attempt prevented a later completion: %+v", confirmed)
	}
}

func TestOperationalCompletionCompetesForOneTransition(t *testing.T) {
	for _, test := range []struct {
		name, action string
		body         map[string]any
		winner       string
	}{
		{"another completion", "completion", map[string]any{"version": "0", "payment_method": "cash"}, "completed"},
		{"cancellation", "cancellation", map[string]any{"version": "0", "reason": "Solicitação registrada"}, "canceled"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newPublicCancellationFixture(t)
			fixture.clock.Store(fixture.now.Add(time.Hour).Unix())
			path := completionPath(fixture.appointmentID)
			assertStatus(t, fixture.owner.request(t, http.MethodPost, path, map[string]string{"version": "invalid"}), http.StatusBadRequest)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			gate, err := integrationPool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer gate.Rollback(context.Background())
			if _, err := gate.Exec(ctx, "SELECT id FROM users WHERE id = $1 FOR UPDATE", fixture.pair.professionalID); err != nil {
				t.Fatal(err)
			}
			completion := operationalBookingRequest(t, ctx, fixture.publicBookingFixture, map[string]any{"version": "0", "payment_method": "pix"})
			completion.URL.Path = path
			rival := operationalBookingRequest(t, ctx, fixture.publicBookingFixture, test.body)
			rival.URL.Path = operationalBookingPath + "/" + fixture.appointmentID.String() + "/" + test.action
			first := startScheduleRequest(fixture.owner.client, completion)
			second := startScheduleRequest(fixture.owner.client, rival)
			waitForBlockedDatabaseQueryCount(t, ctx, "LockProfessionalUser", 2)
			if err := gate.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			completed, other := finishScheduleRequest(t, ctx, first), finishScheduleRequest(t, ctx, second)
			state, records := "completed", 1
			if completed.StatusCode == http.StatusOK {
				readAgendaStateUpdate(t, completed)
				assertScheduleError(t, other, http.StatusConflict, "appointment_changed")
			} else {
				readAgendaStateUpdate(t, other)
				assertScheduleError(t, completed, http.StatusConflict, "appointment_changed")
				if state = test.winner; state != "completed" {
					records = 0
				}
			}
			assertBlockImpactAppointment(t, fixture.appointmentID, state, 1)
			assertServiceRecordCount(t, fixture.appointmentID, records)
		})
	}
}
