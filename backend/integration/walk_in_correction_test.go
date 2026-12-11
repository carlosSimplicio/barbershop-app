//go:build integration

package integration_test

import (
	"context"
	"net/http"
	"reflect"
	"strconv"
	"testing"
	"time"

	api "barbershop-app/backend/openapi/generated"

	"github.com/google/uuid"
)

func walkInActionPath(id uuid.UUID, action string) string {
	return walkInPath + "/" + id.String() + "/" + action
}

func newWalkIn(t *testing.T, commission map[string]any) (publicBookingFixture, api.WalkIn) {
	t.Helper()
	fixture := newPublicBookingFixture(t)
	assertStatus(t, fixture.owner.request(t, http.MethodPut, "/api/v1/professionals/"+fixture.pair.professionalID+"/commission", commission), http.StatusOK)
	registered := decodeWalkIn(t, fixture.owner.request(t, http.MethodPost, walkInPath, walkInBody(fixture, fixture.now.Add(-time.Hour), nil)), http.StatusCreated)
	return fixture, registered.WalkIn
}

func assertWalkInState(t *testing.T, id uuid.UUID, version int64, corrections int, voided bool) {
	t.Helper()
	var actualVersion int64
	var actualCorrections int
	var actualVoided bool
	err := integrationPool.QueryRow(t.Context(), `SELECT walk_in_version, voided_at IS NOT NULL,
		(SELECT count(*) FROM service_record_corrections WHERE service_record_id = $1) FROM service_records WHERE id = $1`, id).
		Scan(&actualVersion, &actualVoided, &actualCorrections)
	if err != nil || actualVersion != version || actualCorrections != corrections || actualVoided != voided {
		t.Fatalf("walk-in = (version %d, %d corrections, voided %t), err=%v", actualVersion, actualCorrections, actualVoided, err)
	}
}

func TestWalkInCorrectionRecalculatesWithTheRecordedRule(t *testing.T) {
	for _, test := range []struct {
		name     string
		rule     map[string]any
		charged  int
		method   string
		expected int32
	}{
		{"percentage", commissionBody("percentage", "rate_basis_points", 1255), 500, "cash", 63},
		{"fixed above the new amount", commissionBody("fixed", "amount_cents", 350), 300, "card", 300},
		{"charged to free", commissionBody("fixed", "amount_cents", 350), 0, "", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture, registered := newWalkIn(t, test.rule)
			assertStatus(t, fixture.owner.request(t, http.MethodPut, "/api/v1/professionals/"+fixture.pair.professionalID+"/commission",
				commissionBody("percentage", "rate_basis_points", 10_000)), http.StatusOK)
			// The owner can still fix the records of a professional who left.
			assertStatus(t, fixture.owner.request(t, http.MethodPost, "/api/v1/professionals/"+fixture.pair.professionalID+"/deactivation", nil), http.StatusOK)
			fixture.clock.Store(fixture.now.Add(time.Hour).Unix())
			path, input := walkInActionPath(registered.Id, "correction"), completionCorrectionInput("0", test.charged, test.method)
			corrected := decodeWalkIn(t, fixture.owner.request(t, http.MethodPost, path, input), http.StatusOK).WalkIn
			completion := corrected.Completion
			if corrected.Version != "1" || corrected.PriceCents != 1000 || completion.ChargedAmountCents != int32(test.charged) ||
				completion.CommissionAmountCents != test.expected || !completion.CompletedAt.Equal(registered.OccurredAt) ||
				(completion.PaymentMethod == nil) != (test.method == "") {
				t.Fatalf("unexpected correction: %+v", corrected)
			}
			if replay := decodeWalkIn(t, fixture.owner.request(t, http.MethodPost, path, input), http.StatusOK).WalkIn; !reflect.DeepEqual(corrected, replay) {
				t.Fatalf("unexpected replay: %+v", replay)
			}
			unchanged := decodeWalkIn(t, fixture.owner.request(t, http.MethodPost, path, completionCorrectionInput("1", test.charged, test.method)), http.StatusOK).WalkIn
			if !reflect.DeepEqual(corrected, unchanged) {
				t.Fatalf("equal data changed the record: %+v", unchanged)
			}
			assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, completionCorrectionInput("0", 999, "pix")), http.StatusConflict, "walk_in_changed")
			assertWalkInState(t, registered.Id, 1, 1, false)
			back := decodeWalkIn(t, fixture.owner.request(t, http.MethodPost, path, completionCorrectionInput("1", 1000, "pix")), http.StatusOK).WalkIn
			if back.Version != "2" || !reflect.DeepEqual(back.Completion, registered.Completion) {
				t.Fatalf("unexpected second correction: %+v", back)
			}
			assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, input), http.StatusConflict, "walk_in_changed")
		})
	}
}

func TestWalkInVoidIsFinalAndKeepsTheOriginalValues(t *testing.T) {
	fixture, registered := newWalkIn(t, commissionBody("percentage", "rate_basis_points", 1000))
	// A clock that moves backward must not affect the recovery of the same request.
	fixture.clock.Store(fixture.now.Add(-30 * time.Minute).Unix())
	path := walkInActionPath(registered.Id, "void")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, completionVoidInput("1")), http.StatusConflict, "walk_in_changed")
	voided := decodeWalkIn(t, fixture.owner.request(t, http.MethodPost, path, completionVoidInput("0")), http.StatusOK).WalkIn
	if voided.Version != "1" || voided.Completion.VoidedAt == nil || voided.Completion.ChargedAmountCents != 1000 || voided.Completion.CommissionAmountCents != 100 {
		t.Fatalf("unexpected void: %+v", voided)
	}
	if replay := decodeWalkIn(t, fixture.owner.request(t, http.MethodPost, path, completionVoidInput("0")), http.StatusOK).WalkIn; !reflect.DeepEqual(voided, replay) {
		t.Fatalf("unexpected replay: %+v", replay)
	}
	another := completionVoidInput("0")
	another["reason"] = "Outro motivo"
	for _, refused := range []*http.Response{
		fixture.owner.request(t, http.MethodPost, path, another),
		fixture.owner.request(t, http.MethodPost, path, completionVoidInput("1")),
		fixture.owner.request(t, http.MethodPost, walkInActionPath(registered.Id, "correction"), completionCorrectionInput("1", 500, "pix")),
		fixture.owner.request(t, http.MethodPost, walkInActionPath(registered.Id, "correction"), completionCorrectionInput("1", 1000, "pix")),
	} {
		assertScheduleError(t, refused, http.StatusConflict, "walk_in_changed")
	}
	assertWalkInState(t, registered.Id, 1, 0, true)
}

func TestWalkInChangesEnforceScopeAndInput(t *testing.T) {
	booked, _ := newCompletedFixture(t, commissionBody("percentage", "rate_basis_points", 1000))
	fixture := booked.publicBookingFixture
	registered := decodeWalkIn(t, fixture.owner.request(t, http.MethodPost, walkInPath, walkInBody(fixture, fixture.now, nil)), http.StatusCreated).WalkIn
	professional := agendaProfessional(t, fixture.owner, "pro@"+fixture.pair.slug+".example.test")
	createServicesProfessional(t, fixture.owner, "Outra profissional", "outra-avulsa@example.test")
	other := agendaProfessional(t, fixture.owner, "outra-avulsa@example.test")
	foreign := independentClient(t, fixture.owner)
	registration := defaultOwnerRegistration()
	registration.Slug, registration.Email = "correcao-vizinha", "correcao-vizinha@example.test"
	registerAndConfirmOwner(t, foreign, registration)
	includeAvailabilityTrialTime(t, availabilityPair{establishmentID: authenticatedEstablishmentID(t, foreign)}, fixture.now)
	var bookedRecord uuid.UUID
	if err := integrationPool.QueryRow(t.Context(), "SELECT id FROM service_records WHERE appointment_id = $1", booked.appointmentID).Scan(&bookedRecord); err != nil {
		t.Fatal(err)
	}

	for action, input := range map[string]map[string]any{
		"correction": completionCorrectionInput("0", 500, "pix"), "void": completionVoidInput("0"),
	} {
		path := walkInActionPath(registered.Id, action)
		assertScheduleError(t, professional.request(t, http.MethodPost, path, input), http.StatusForbidden, "forbidden")
		assertScheduleError(t, foreign.request(t, http.MethodPost, path, input), http.StatusNotFound, "walk_in_not_found")
		// A record that belongs to an appointment is only changed through the appointment.
		assertScheduleError(t, fixture.owner.request(t, http.MethodPost, walkInActionPath(bookedRecord, action), input), http.StatusNotFound, "walk_in_not_found")
		withoutCSRF := fixture.start(t, t.Context(), input)
		withoutCSRF.URL.Path = path
		response, err := fixture.owner.client.Do(withoutCSRF)
		if err != nil {
			t.Fatal(err)
		}
		assertScheduleError(t, response, http.StatusForbidden, "csrf_failed")
		for _, field := range []string{"version", "reason"} {
			refused := map[string]any{}
			for key, value := range input {
				refused[key] = value
			}
			refused[field] = " "
			assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, refused), http.StatusBadRequest, "validation_failed")
		}
	}
	for _, input := range []map[string]any{
		completionCorrectionInput("0", -1, "pix"), completionCorrectionInput("0", 10_000_000, "pix"),
		completionCorrectionInput("0", 500, ""), completionCorrectionInput("0", 0, "pix"), completionCorrectionInput("0", 500, "check"),
	} {
		assertScheduleError(t, fixture.owner.request(t, http.MethodPost, walkInActionPath(registered.Id, "correction"), input), http.StatusBadRequest, "validation_failed")
	}
	assertWalkInState(t, registered.Id, 0, 0, false)

	history := walkInActionPath(registered.Id, "history")
	assertStatus(t, professional.request(t, http.MethodGet, history, nil), http.StatusOK)
	for _, client := range []*testApplication{other, foreign} {
		assertScheduleError(t, client.request(t, http.MethodGet, history, nil), http.StatusNotFound, "walk_in_not_found")
	}
	assertScheduleError(t, fixture.owner.request(t, http.MethodGet, walkInActionPath(bookedRecord, "history"), nil), http.StatusNotFound, "walk_in_not_found")
	assertStatus(t, fixture.owner.request(t, http.MethodGet, history+"?limit=0", nil), http.StatusBadRequest)

	expireAvailabilityTrialAt(t, fixture.pair, fixture.now)
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, walkInActionPath(registered.Id, "void"), completionVoidInput("0")), http.StatusForbidden, "read_only")
	assertStatus(t, fixture.owner.request(t, http.MethodGet, history, nil), http.StatusOK)
}

func TestWalkInHistoryListsRegistrationCorrectionsAndVoidInOrder(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	professional := agendaProfessional(t, fixture.owner, "pro@"+fixture.pair.slug+".example.test")
	registered := decodeWalkIn(t, professional.request(t, http.MethodPost, walkInPath, walkInBody(fixture, fixture.now.Add(-time.Hour), nil)), http.StatusCreated).WalkIn
	step := func(minutes int) { fixture.clock.Store(fixture.now.Add(time.Duration(minutes) * time.Minute).Unix()) }
	step(1)
	decodeWalkIn(t, fixture.owner.request(t, http.MethodPost, walkInActionPath(registered.Id, "correction"), completionCorrectionInput("0", 0, "")), http.StatusOK)
	// The same instant twice proves that the order does not depend on the clock.
	decodeWalkIn(t, fixture.owner.request(t, http.MethodPost, walkInActionPath(registered.Id, "correction"), completionCorrectionInput("1", 500, "cash")), http.StatusOK)
	decodeWalkIn(t, fixture.owner.request(t, http.MethodPost, walkInActionPath(registered.Id, "void"), completionVoidInput("2")), http.StatusOK)

	owner := map[string]any{"source": "staff", "role": "owner"}
	free := map[string]any{"charged_amount_cents": 0.0, "commission_amount_cents": 0.0}
	cash := map[string]any{"charged_amount_cents": 500.0, "commission_amount_cents": 0.0, "payment_method": "cash"}
	pix := map[string]any{"charged_amount_cents": 1000.0, "commission_amount_cents": 0.0, "payment_method": "pix"}
	corrected, at := fixture.now.Add(time.Minute).Format(time.RFC3339), fixture.now.Format(time.RFC3339)
	expected := []map[string]any{
		{"kind": "receipt_void", "changed_at": corrected, "actor": owner, "reason": "Lançado por engano", "receipt": cash},
		{"kind": "receipt_correction", "changed_at": corrected, "actor": owner, "reason": completionCorrectionReason, "before": free, "after": cash},
		{"kind": "receipt_correction", "changed_at": corrected, "actor": owner, "reason": completionCorrectionReason, "before": pix, "after": free},
		{"kind": "walk_in_registration", "changed_at": at, "actor": map[string]any{"source": "staff", "role": "professional", "professional_name": "Profissional"}},
	}
	for _, client := range []*testApplication{fixture.owner, professional} {
		for offset, want := range expected {
			response := client.request(t, http.MethodGet, walkInActionPath(registered.Id, "history")+"?limit=1&offset="+strconv.Itoa(offset), nil)
			assertStatus(t, response, http.StatusOK)
			assertAvailabilityNoStore(t, response)
			var page map[string]any
			decodeJSON(t, response, &page)
			items := page["items"].([]any)
			if len(items) != 1 || page["has_more"] != (offset < len(expected)-1) || page["walk_in_id"] != registered.Id.String() || page["time_zone"] != saoPauloScheduleZone {
				t.Fatalf("unexpected page at %d: %+v", offset, page)
			}
			got := items[0].(map[string]any)
			if got["id"] == "" {
				t.Fatalf("missing identifier at %d: %+v", offset, got)
			}
			delete(got, "id")
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("entry %d:\n got %+v\nwant %+v", offset, got, want)
			}
		}
	}
}

func TestWalkInCorrectionAndVoidCompeteForTheSameVersion(t *testing.T) {
	fixture, registered := newWalkIn(t, commissionBody("percentage", "rate_basis_points", 1000))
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
	start := func(action string, input map[string]any) <-chan scheduleRequestResult {
		request := operationalBookingRequest(t, ctx, fixture, input)
		request.URL.Path = walkInActionPath(registered.Id, action)
		return startScheduleRequest(fixture.owner.client, request)
	}
	correction, void := start("correction", completionCorrectionInput("0", 500, "cash")), start("void", completionVoidInput("0"))
	waitForBlockedDatabaseQueryCount(t, ctx, "LockProfessionalUser", 2)
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	corrected, voided := finishScheduleRequest(t, ctx, correction), finishScheduleRequest(t, ctx, void)
	if corrected.StatusCode == http.StatusOK {
		assertScheduleError(t, voided, http.StatusConflict, "walk_in_changed")
		assertWalkInState(t, registered.Id, 1, 1, false)
	} else {
		assertStatus(t, voided, http.StatusOK)
		assertScheduleError(t, corrected, http.StatusConflict, "walk_in_changed")
		assertWalkInState(t, registered.Id, 1, 0, true)
	}
}

func TestWalkInCorrectionFailureKeepsTheOriginalReceipt(t *testing.T) {
	fixture, registered := newWalkIn(t, commissionBody("percentage", "rate_basis_points", 1000))
	runLookupSQL(t, `CREATE FUNCTION refuse_walk_in_correction() RETURNS trigger LANGUAGE plpgsql AS
		$$ BEGIN RAISE EXCEPTION 'refused for the test'; END; $$`)
	runLookupSQL(t, `CREATE TRIGGER refuse_walk_in_correction BEFORE INSERT ON service_record_corrections
		FOR EACH ROW EXECUTE FUNCTION refuse_walk_in_correction()`)
	remove := func() {
		if _, err := integrationPool.Exec(context.Background(), "DROP FUNCTION IF EXISTS refuse_walk_in_correction() CASCADE"); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(remove)
	path, input := walkInActionPath(registered.Id, "correction"), completionCorrectionInput("0", 500, "cash")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, path, input), http.StatusInternalServerError, "internal_error")
	assertWalkInState(t, registered.Id, 0, 0, false)
	remove()
	if corrected := decodeWalkIn(t, fixture.owner.request(t, http.MethodPost, path, input), http.StatusOK).WalkIn; corrected.Completion.CommissionAmountCents != 50 {
		t.Fatalf("unexpected correction after the failure: %+v", corrected)
	}
}
