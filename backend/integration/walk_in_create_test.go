//go:build integration

package integration_test

import (
	"context"
	"maps"
	"net/http"
	"reflect"
	"testing"
	"time"

	api "barbershop-app/backend/openapi/generated"

	"github.com/google/uuid"
)

const walkInPath = "/api/v1/walk-ins"

func walkInBody(fixture publicBookingFixture, occurredAt time.Time, changes map[string]any) map[string]any {
	body := map[string]any{
		"operation_key": uuid.NewString(), "professional_id": fixture.pair.professionalID, "service_id": fixture.pair.serviceID,
		"occurred_at": occurredAt.Format(time.RFC3339), "time_zone": saoPauloScheduleZone,
		"expected_price_cents": 1000, "payment_method": "pix",
	}
	maps.Copy(body, changes)
	return body
}

func decodeWalkIn(t *testing.T, response *http.Response, status int) api.WalkInConfirmation {
	t.Helper()
	assertStatus(t, response, status)
	assertAvailabilityNoStore(t, response)
	var confirmation api.WalkInConfirmation
	decodeJSON(t, response, &confirmation)
	if confirmation.WalkIn.Id == uuid.Nil || confirmation.TimeZone != saoPauloScheduleZone {
		t.Fatalf("unexpected walk-in confirmation: %+v", confirmation)
	}
	return confirmation
}

func assertWalkIns(t *testing.T, establishmentID string, walkIns, clients int, operational bool) {
	t.Helper()
	var actualWalkIns, operations, actualClients int
	var started bool
	err := integrationPool.QueryRow(t.Context(), `SELECT
		(SELECT count(*) FROM service_records WHERE establishment_id = $1 AND appointment_id IS NULL),
		(SELECT count(*) FROM walk_in_creation_operations WHERE establishment_id = $1),
		(SELECT count(*) FROM clients WHERE establishment_id = $1),
		operational_data_started_at IS NOT NULL
		FROM establishments WHERE id = $1`, establishmentID).Scan(&actualWalkIns, &operations, &actualClients, &started)
	if err != nil || actualWalkIns != walkIns || operations != walkIns || actualClients != clients || started != operational {
		t.Fatalf("persistence = (%d walk-ins, %d operations, %d clients, operational %t), error = %v", actualWalkIns, operations, actualClients, started, err)
	}
}

func TestProfessionalRegistersOnlyOwnWalkInsOfTodayAndYesterday(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	professional := agendaProfessional(t, fixture.owner, "pro@"+fixture.pair.slug+".example.test")
	other := createServicesProfessional(t, fixture.owner, "Outra profissional", "outro-avulso@example.test")
	setProfessionalPair(t, fixture.owner, other, fixture.pair.serviceID, true)
	assertStatus(t, fixture.owner.request(t, http.MethodPut, "/api/v1/professionals/"+fixture.pair.professionalID+"/commission",
		commissionBody("percentage", "rate_basis_points", 1255)), http.StatusOK)
	midnight := time.Date(2027, time.January, 4, 3, 0, 0, 0, time.UTC)
	yesterday := midnight.AddDate(0, 0, -1)

	for _, refused := range []struct {
		name, code string
		status     int
		changes    map[string]any
	}{
		{"another professional", "forbidden", http.StatusForbidden, map[string]any{"professional_id": other}},
		{"registered price as charged amount", "forbidden", http.StatusForbidden, map[string]any{"charged_amount_cents": 1000}},
		{"day before yesterday", "validation_failed", http.StatusBadRequest, map[string]any{"occurred_at": yesterday.Add(-time.Second).Format(time.RFC3339)}},
		{"future", "validation_failed", http.StatusBadRequest, map[string]any{"occurred_at": fixture.now.Add(time.Second).Format(time.RFC3339)}},
	} {
		t.Run(refused.name, func(t *testing.T) {
			assertScheduleError(t, professional.request(t, http.MethodPost, walkInPath, walkInBody(fixture, fixture.now, refused.changes)), refused.status, refused.code)
		})
	}
	assertWalkIns(t, fixture.pair.establishmentID, 0, 0, false)

	body := walkInBody(fixture, yesterday, nil)
	first := decodeWalkIn(t, professional.request(t, http.MethodPost, walkInPath, body), http.StatusCreated)
	registered := first.WalkIn
	// 12.55% of 1000 cents is 125.5 cents.
	if registered.ProfessionalId.String() != fixture.pair.professionalID || registered.ServiceId.String() != fixture.pair.serviceID ||
		registered.ClientName != nil || !registered.OccurredAt.Equal(yesterday) || !registered.RegisteredAt.Equal(fixture.now) ||
		registered.Version != "0" || registered.PriceCents != 1000 || registered.Completion.ChargedAmountCents != 1000 ||
		registered.Completion.CommissionAmountCents != 126 || registered.Completion.PaymentMethod == nil || *registered.Completion.PaymentMethod != "pix" ||
		!registered.Completion.CompletedAt.Equal(yesterday) || registered.Completion.VoidedAt != nil {
		t.Fatalf("unexpected walk-in: %+v", registered)
	}
	assertWalkIns(t, fixture.pair.establishmentID, 1, 0, true)
	var author string
	if err := integrationPool.QueryRow(t.Context(), "SELECT completed_by::text FROM service_records WHERE id = $1", registered.Id).Scan(&author); err != nil || author != fixture.pair.professionalID {
		t.Fatalf("author=%s err=%v", author, err)
	}

	// The same attempt is recovered after midnight and after the offering changes.
	tomorrow := fixture.now.Add(24 * time.Hour)
	includeAvailabilityTrialTime(t, fixture.pair, tomorrow)
	fixture.clock.Store(tomorrow.Unix())
	assertStatus(t, fixture.owner.request(t, http.MethodPatch, "/api/v1/services/"+fixture.pair.serviceID, map[string]int{"price_cents": 9000}), http.StatusOK)
	setProfessionalPair(t, fixture.owner, fixture.pair.professionalID, fixture.pair.serviceID, false)
	if replay := decodeWalkIn(t, professional.request(t, http.MethodPost, walkInPath, body), http.StatusCreated); !reflect.DeepEqual(first, replay) {
		t.Fatalf("unexpected replay: %+v / %+v", first, replay)
	}
	changed := maps.Clone(body)
	changed["payment_method"] = "cash"
	assertScheduleError(t, professional.request(t, http.MethodPost, walkInPath, changed), http.StatusConflict, "operation_conflict")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, walkInPath, body), http.StatusConflict, "operation_conflict")
	assertWalkIns(t, fixture.pair.establishmentID, 1, 0, true)
	expireAvailabilityTrialAt(t, fixture.pair, tomorrow)
	assertScheduleError(t, professional.request(t, http.MethodPost, walkInPath, body), http.StatusForbidden, "read_only")
}

func TestOwnerRegistersPastWalkInsWithTheChargedAmount(t *testing.T) {
	for _, test := range []struct {
		name         string
		price        int
		changes      map[string]any
		charged, fee int32
		method       string
	}{
		{"service price", 1000, nil, 1000, 350, "pix"},
		{"discount below the fixed commission", 1000, map[string]any{"charged_amount_cents": 300, "payment_method": "cash"}, 300, 300, "cash"},
		{"surcharge", 1000, map[string]any{"charged_amount_cents": 9_999_999, "payment_method": "card"}, 9_999_999, 350, "card"},
		{"charged to free", 1000, map[string]any{"charged_amount_cents": 0, "payment_method": nil}, 0, 0, ""},
		{"free service", 0, map[string]any{"expected_price_cents": 0, "payment_method": nil}, 0, 0, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newPublicBookingFixture(t)
			assertStatus(t, fixture.owner.request(t, http.MethodPut, serviceCommissionPath(fixture.pair.professionalID, fixture.pair.serviceID),
				commissionBody("fixed", "amount_cents", 350)), http.StatusOK)
			assertStatus(t, fixture.owner.request(t, http.MethodPatch, "/api/v1/services/"+fixture.pair.serviceID, map[string]int{"price_cents": test.price}), http.StatusOK)
			occurredAt := fixture.now.AddDate(0, -2, 0)
			body := walkInBody(fixture, occurredAt, test.changes)
			if body["payment_method"] == nil {
				delete(body, "payment_method")
			}
			confirmed := decodeWalkIn(t, fixture.owner.request(t, http.MethodPost, walkInPath, body), http.StatusCreated).WalkIn
			completion := confirmed.Completion
			if !confirmed.OccurredAt.Equal(occurredAt) || !completion.CompletedAt.Equal(occurredAt) || !confirmed.RegisteredAt.Equal(fixture.now) ||
				confirmed.PriceCents != int32(test.price) || completion.ChargedAmountCents != test.charged || completion.CommissionAmountCents != test.fee ||
				(completion.PaymentMethod == nil) != (test.method == "") || completion.PaymentMethod != nil && string(*completion.PaymentMethod) != test.method {
				t.Fatalf("unexpected walk-in: %+v", confirmed)
			}
		})
	}
}

func TestWalkInIdentifiesTheClientOnlyWhenInformed(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	register := func(client any) api.WalkIn {
		t.Helper()
		return decodeWalkIn(t, fixture.owner.request(t, http.MethodPost, walkInPath,
			walkInBody(fixture, fixture.now, map[string]any{"client": client})), http.StatusCreated).WalkIn
	}
	for _, invalid := range []any{
		nil, "Cliente", map[string]any{}, map[string]any{"name": "Cliente fictício"}, map[string]any{"phone": "(11) 0000-0000"},
		map[string]any{"name": " ", "phone": "(11) 0000-0000"}, map[string]any{"name": "Cliente fictício", "phone": "123"},
		map[string]any{"name": "Cliente fictício", "phone": "(11) 0000-0000", "email": "cliente@example.test"},
	} {
		assertScheduleError(t, fixture.owner.request(t, http.MethodPost, walkInPath,
			walkInBody(fixture, fixture.now, map[string]any{"client": invalid})), http.StatusBadRequest, "validation_failed")
	}
	assertWalkIns(t, fixture.pair.establishmentID, 0, 0, false)

	for _, name := range []string{" Cliente fictício ", "Outro nome"} {
		registered := register(map[string]any{"name": name, "phone": "(11) 0000-0000"})
		if registered.ClientName == nil || *registered.ClientName != "Cliente fictício" {
			t.Fatalf("unexpected client: %+v", registered)
		}
	}
	assertWalkIns(t, fixture.pair.establishmentID, 2, 1, true)
}

func TestWalkInRefusesInvalidRequestsAndUnavailableOfferings(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	post := func(changes map[string]any, removed ...string) *http.Response {
		t.Helper()
		body := walkInBody(fixture, fixture.now, changes)
		for _, field := range removed {
			delete(body, field)
		}
		return fixture.owner.request(t, http.MethodPost, walkInPath, body)
	}
	for _, field := range []string{"operation_key", "professional_id", "service_id", "occurred_at", "time_zone", "expected_price_cents", "payment_method"} {
		assertScheduleError(t, post(nil, field), http.StatusBadRequest, "validation_failed")
		assertScheduleError(t, post(map[string]any{field: nil}), http.StatusBadRequest, "validation_failed")
	}
	for _, changes := range []map[string]any{
		{"unknown": true}, {"payment_method": "check"}, {"charged_amount_cents": nil}, {"charged_amount_cents": -1},
		{"charged_amount_cents": 10_000_000}, {"charged_amount_cents": 0}, {"expected_price_cents": -1}, {"time_zone": "Invalid/Zone"},
		{"occurred_at": "2027-01-04"}, {"occurred_at": fixture.now.Add(time.Second).Format(time.RFC3339)}, {"operation_key": uuid.Nil},
	} {
		assertScheduleError(t, post(changes), http.StatusBadRequest, "validation_failed")
	}
	withoutCSRF := fixture.start(t, t.Context(), walkInBody(fixture, fixture.now, nil))
	withoutCSRF.URL.Path = walkInPath
	response, err := fixture.owner.client.Do(withoutCSRF)
	if err != nil {
		t.Fatal(err)
	}
	assertScheduleError(t, response, http.StatusForbidden, "csrf_failed")

	assertScheduleError(t, post(map[string]any{"time_zone": "America/Manaus"}), http.StatusConflict, "time_zone_changed")
	assertStatus(t, fixture.owner.request(t, http.MethodPatch, "/api/v1/services/"+fixture.pair.serviceID, map[string]int{"price_cents": 1800}), http.StatusOK)
	changed := post(nil)
	assertStatus(t, changed, http.StatusConflict)
	var conflict api.WalkInConflictResponse
	decodeJSON(t, changed, &conflict)
	if conflict.Code != "price_changed" || conflict.CurrentPriceCents == nil || *conflict.CurrentPriceCents != 1800 {
		t.Fatalf("unexpected price conflict: %+v", conflict)
	}
	current := map[string]any{"expected_price_cents": 1800}

	foreign := independentClient(t, fixture.owner)
	registration := defaultOwnerRegistration()
	registration.Slug, registration.Email = "avulso-vizinho", "avulso-vizinho@example.test"
	registerAndConfirmOwner(t, foreign, registration)
	includeAvailabilityTrialTime(t, availabilityPair{establishmentID: authenticatedEstablishmentID(t, foreign)}, fixture.now)
	assertScheduleError(t, foreign.request(t, http.MethodPost, walkInPath, walkInBody(fixture, fixture.now, current)), http.StatusNotFound, "not_found")

	setProfessionalPair(t, fixture.owner, fixture.pair.professionalID, fixture.pair.serviceID, false)
	assertScheduleError(t, post(current), http.StatusNotFound, "not_found")
	setProfessionalPair(t, fixture.owner, fixture.pair.professionalID, fixture.pair.serviceID, true)
	status := "/api/v1/services/" + fixture.pair.serviceID + "/status"
	assertStatus(t, fixture.owner.request(t, http.MethodPut, status, map[string]bool{"active": false}), http.StatusOK)
	assertScheduleError(t, post(current), http.StatusNotFound, "not_found")
	assertStatus(t, fixture.owner.request(t, http.MethodPut, status, map[string]bool{"active": true}), http.StatusOK)
	assertStatus(t, fixture.owner.request(t, http.MethodPost, "/api/v1/professionals/"+fixture.pair.professionalID+"/deactivation", nil), http.StatusOK)
	assertScheduleError(t, post(current), http.StatusNotFound, "not_found")
	assertWalkIns(t, fixture.pair.establishmentID, 0, 0, false)
}

func TestWalkInDoesNotOccupyTheSchedule(t *testing.T) {
	fixture := newPublicCancellationFixture(t)
	start := fixture.now.Add(15 * time.Minute)
	fixture.clock.Store(start.Unix())
	// The client booked for this instant is still scheduled.
	decodeWalkIn(t, fixture.owner.request(t, http.MethodPost, walkInPath, walkInBody(fixture.publicBookingFixture, start, nil)), http.StatusCreated)
	assertBlockImpactAppointment(t, fixture.appointmentID, "scheduled", 0)
}

func TestWalkInKeepsTheCommissionInForceWhenRegistered(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	commissionPath := "/api/v1/professionals/" + fixture.pair.professionalID + "/commission"
	assertStatus(t, fixture.owner.request(t, http.MethodPut, commissionPath, commissionBody("percentage", "rate_basis_points", 1000)), http.StatusOK)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	gate, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback(context.Background())
	if _, err := gate.Exec(ctx, "LOCK TABLE service_records IN SHARE MODE"); err != nil {
		t.Fatal(err)
	}
	creation := operationalBookingRequest(t, ctx, fixture, walkInBody(fixture, fixture.now, nil))
	creation.URL.Path = walkInPath
	pendingCreation := startScheduleRequest(fixture.owner.client, creation)
	waitForBlockedDatabaseQuery(t, ctx, "InsertWalkIn")
	update := operationalBookingRequest(t, ctx, fixture, commissionBody("percentage", "rate_basis_points", 2000))
	update.Method, update.URL.Path = http.MethodPut, commissionPath
	pendingUpdate := startScheduleRequest(fixture.owner.client, update)
	waitForBlockedDatabaseQuery(t, ctx, "LockProfessionalUser")
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	confirmed := decodeWalkIn(t, finishScheduleRequest(t, ctx, pendingCreation), http.StatusCreated)
	if confirmed.WalkIn.Completion.CommissionAmountCents != 100 {
		t.Fatalf("unexpected commission: %+v", confirmed)
	}
	assertStatus(t, finishScheduleRequest(t, ctx, pendingUpdate), http.StatusOK)
}

func TestConcurrentWalkInAttemptsCreateOneRecord(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	body := walkInBody(fixture, fixture.now, map[string]any{"client": map[string]any{"name": "Cliente fictício", "phone": "(11) 0000-0000"}})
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
	start := func() <-chan scheduleRequestResult {
		request := operationalBookingRequest(t, ctx, fixture, body)
		request.URL.Path = walkInPath
		return startScheduleRequest(fixture.owner.client, request)
	}
	first, second := start(), start()
	waitForBlockedDatabaseQueryCount(t, ctx, "LockProfessionalUser", 2)
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	left := decodeWalkIn(t, finishScheduleRequest(t, ctx, first), http.StatusCreated)
	right := decodeWalkIn(t, finishScheduleRequest(t, ctx, second), http.StatusCreated)
	if !reflect.DeepEqual(left, right) {
		t.Fatalf("concurrent attempts diverged: %+v / %+v", left, right)
	}
	assertWalkIns(t, fixture.pair.establishmentID, 1, 1, true)
}
