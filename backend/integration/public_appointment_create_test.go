//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	api "barbershop-app/backend/openapi/generated"

	"github.com/google/uuid"
)

type publicBookingFixture struct {
	owner, anonymous *testApplication
	pair             availabilityPair
	clock            *atomic.Int64
	now              time.Time
	path             string
	input            map[string]any
}

func newPublicBookingFixture(t *testing.T) publicBookingFixture {
	t.Helper()
	return newPublicBookingFixtureWithApplication(t, newTestApplicationWithAvailabilityClock)
}

func newPublicBookingFixtureWithApplication(t *testing.T, application func(*testing.T, func() time.Time) *testApplication) publicBookingFixture {
	t.Helper()
	now := time.Date(2027, time.January, 4, 12, 0, 0, 0, time.UTC)
	clock := new(atomic.Int64)
	owner := application(t, func() time.Time {
		if seconds := clock.Load(); seconds != 0 {
			return time.Unix(seconds, 0).UTC()
		}
		return time.Now()
	})
	pair := createAvailabilityPair(t, owner, defaultOwnerRegistration(), 30, true)
	includeAvailabilityTrialTime(t, pair, now)
	clock.Store(now.Unix())
	saveSchedule(t, owner, pair.professionalID, []api.ProfessionalWorkPeriod{{Weekday: 1, StartTime: "09:00", EndTime: "11:30"}})
	return publicBookingFixture{
		owner: owner, anonymous: independentClient(t, owner), pair: pair, clock: clock, now: now,
		path: "/api/v1/public/establishments/" + pair.slug + "/appointments",
		input: map[string]any{
			"operation_key": uuid.NewString(), "service_id": pair.serviceID, "professional_id": pair.professionalID,
			"starts_at": now.Add(15 * time.Minute).Format(time.RFC3339), "time_zone": saoPauloScheduleZone,
			"expected_price_cents": 1000, "expected_duration_minutes": 30, "name": "Cliente fictício", "phone": "(11) 0000-0000",
		},
	}
}

func (fixture publicBookingFixture) post(t *testing.T, input map[string]any) *http.Response {
	t.Helper()
	return fixture.anonymous.request(t, http.MethodPost, fixture.path, input)
}

func (fixture publicBookingFixture) start(t *testing.T, ctx context.Context, input map[string]any) *http.Request {
	t.Helper()
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, fixture.anonymous.server.URL+fixture.path, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", trustedOrigin)
	return request
}

func (fixture publicBookingFixture) assertPersisted(t *testing.T, clients, appointments int, operational bool) {
	t.Helper()
	var actualClients, actualAppointments, operations int
	var started bool
	err := integrationPool.QueryRow(context.Background(), `SELECT
		(SELECT count(*) FROM clients WHERE establishment_id = $1),
		(SELECT count(*) FROM appointments WHERE establishment_id = $1),
		(SELECT count(*) FROM appointment_creation_operations WHERE establishment_id = $1),
		operational_data_started_at IS NOT NULL
		FROM establishments WHERE id = $1`, fixture.pair.establishmentID).Scan(&actualClients, &actualAppointments, &operations, &started)
	if err != nil || actualClients != clients || actualAppointments != appointments || operations != appointments || started != operational {
		t.Fatalf("persistence = (%d clients, %d appointments, %d operations, operational %t), error = %v", actualClients, actualAppointments, operations, started, err)
	}
}

func decodePublicAppointment(t *testing.T, response *http.Response) map[string]any {
	t.Helper()
	assertStatus(t, response, http.StatusCreated)
	assertAvailabilityNoStore(t, response)
	var result map[string]any
	decodeJSON(t, response, &result)
	id, _ := result["id"].(string)
	parsed, err := uuid.Parse(id)
	if err != nil || parsed.Version() != 4 || len(result) != 9 || result["starts_at"] == nil || result["ends_at"] == nil ||
		result["price_cents"] == nil || result["duration_minutes"] == nil || result["time_zone"] != saoPauloScheduleZone ||
		result["service_name"] == nil || result["professional_name"] == nil || result["rescheduled"] == nil {
		t.Fatalf("unexpected confirmation fields: %v", result)
	}
	return result
}

func TestPublicAppointmentConfirmsAndReplaysWithoutReplacingClientName(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	if _, err := integrationPool.Exec(context.Background(), `INSERT INTO clients (establishment_id, name, normalized_phone)
		VALUES ($1, 'Nome cadastrado', '+551100000000')`, fixture.pair.establishmentID); err != nil {
		t.Fatal(err)
	}
	first := decodePublicAppointment(t, fixture.post(t, fixture.input))
	if first["starts_at"] != fixture.input["starts_at"] || first["ends_at"] != fixture.now.Add(45*time.Minute).Format(time.RFC3339) ||
		first["price_cents"] != float64(1000) || first["duration_minutes"] != float64(30) {
		t.Fatalf("unexpected booking interval or snapshot: %v", first)
	}
	fixture.assertPersisted(t, 1, 1, true)
	var originalName string
	if err := integrationPool.QueryRow(context.Background(), `SELECT c.name FROM appointments AS a
		JOIN clients AS c ON (c.id, c.establishment_id) = (a.client_id, a.establishment_id) WHERE a.id = $1`, first["id"]).Scan(&originalName); err != nil || originalName != "Nome cadastrado" {
		t.Fatalf("booking did not preserve the existing client: %v", err)
	}
	fixture.clock.Store(fixture.now.Add(45 * time.Minute).Unix())
	assertStatus(t, fixture.owner.request(t, http.MethodPut, "/api/v1/services/"+fixture.pair.serviceID+"/status", map[string]bool{"active": false}), http.StatusOK)
	replay := decodePublicAppointment(t, fixture.post(t, fixture.input))
	if !maps.Equal(replay, first) {
		t.Fatalf("replay did not return persisted confirmation: %v", replay)
	}
	changed := maps.Clone(fixture.input)
	changed["name"] = "Outro nome fictício"
	assertScheduleError(t, fixture.post(t, changed), http.StatusConflict, "operation_conflict")
	fixture.assertPersisted(t, 1, 1, true)
	expireAvailabilityTrialAt(t, fixture.pair, time.Unix(fixture.clock.Load(), 0))
	assertScheduleError(t, fixture.post(t, fixture.input), http.StatusForbidden, "schedule_unavailable")
	includeAvailabilityTrialTime(t, fixture.pair, time.Unix(fixture.clock.Load(), 0))
	if _, err := integrationPool.Exec(context.Background(), `UPDATE establishments SET logo_id = NULL WHERE id = $1`, fixture.pair.establishmentID); err != nil {
		t.Fatal(err)
	}
	assertScheduleError(t, fixture.post(t, fixture.input), http.StatusNotFound, "not_found")
	fixture.assertPersisted(t, 1, 1, true)
}

func TestPublicAppointmentReplayDescribesTheCurrentRescheduledReservation(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	first := decodePublicAppointment(t, fixture.post(t, fixture.input))
	professional := createServicesProfessional(t, fixture.owner, "Outra profissional", "replay-professional@example.test")
	response := fixture.owner.request(t, http.MethodPost, "/api/v1/services", map[string]any{"name": "Outro serviço", "price_cents": 2400, "duration_minutes": 60})
	assertStatus(t, response, http.StatusCreated)
	var destination offeringRecord
	decodeJSON(t, response, &destination)
	newStart := fixture.now.Add(time.Hour)
	runLookupSQL(t, `UPDATE appointments SET service_id = $1, professional_id = $2, starts_at = $3, ends_at = $4,
		price_cents = 2400, duration_minutes = 60, schedule_version = 1 WHERE id = $5`,
		destination.ID, professional, newStart, newStart.Add(time.Hour), first["id"])
	response = fixture.post(t, fixture.input)
	assertStatus(t, response, http.StatusCreated)
	var replay map[string]any
	decodeJSON(t, response, &replay)
	if replay["id"] != first["id"] || replay["service_name"] != "Outro serviço" || replay["professional_name"] != "Outra profissional" ||
		replay["starts_at"] != newStart.Format(time.RFC3339) || replay["ends_at"] != newStart.Add(time.Hour).Format(time.RFC3339) ||
		replay["price_cents"] != float64(2400) || replay["duration_minutes"] != float64(60) || replay["rescheduled"] != true {
		t.Fatalf("replay does not describe the current reservation: %v", replay)
	}
	fixture.assertPersisted(t, 1, 1, true)
}

func TestPublicAppointmentRejectsChangedTermsAndKeepsTheDraftUnpersisted(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	assertStatus(t, fixture.owner.request(t, http.MethodPatch, "/api/v1/services/"+fixture.pair.serviceID,
		map[string]int{"price_cents": 1500, "duration_minutes": 45}), http.StatusOK)
	response := fixture.post(t, fixture.input)
	assertStatus(t, response, http.StatusConflict)
	assertAvailabilityNoStore(t, response)
	var conflict struct {
		Code          string `json:"code"`
		SlotAvailable bool   `json:"slot_available"`
		CurrentTerms  struct {
			Price    int `json:"price_cents"`
			Duration int `json:"duration_minutes"`
		} `json:"current_terms"`
	}
	decodeJSON(t, response, &conflict)
	if conflict.Code != "terms_changed" || !conflict.SlotAvailable || conflict.CurrentTerms.Price != 1500 || conflict.CurrentTerms.Duration != 45 {
		t.Fatalf("invalid terms change response: %+v", conflict)
	}
	fixture.assertPersisted(t, 0, 0, false)
	confirmed := maps.Clone(fixture.input)
	confirmed["operation_key"], confirmed["expected_price_cents"], confirmed["expected_duration_minutes"] = uuid.NewString(), 1500, 45
	created := decodePublicAppointment(t, fixture.post(t, confirmed))
	if created["ends_at"] != fixture.now.Add(time.Hour).Format(time.RFC3339) || created["price_cents"] != float64(1500) {
		t.Fatalf("reconfirmed terms were not applied: %v", created)
	}
	fixture.assertPersisted(t, 1, 1, true)
}

func TestPublicAppointmentReportsWhenAnUpdatedDurationNoLongerFits(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	assertStatus(t, fixture.owner.request(t, http.MethodPatch, "/api/v1/services/"+fixture.pair.serviceID,
		map[string]int{"duration_minutes": 1440}), http.StatusOK)
	response := fixture.post(t, fixture.input)
	assertStatus(t, response, http.StatusConflict)
	var conflict api.PublicAppointmentConflictResponse
	decodeJSON(t, response, &conflict)
	if conflict.Code != "terms_changed" || conflict.SlotAvailable == nil || *conflict.SlotAvailable ||
		conflict.CurrentTerms == nil || conflict.CurrentTerms.DurationMinutes != 1440 {
		t.Fatalf("no-fit terms change response = %+v", conflict)
	}
	fixture.assertPersisted(t, 0, 0, false)
}

func TestPublicAppointmentRemovesConfirmedTimeFromThePublicOffer(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	availabilityPath := fixture.pair.path(fixture.now.Format(time.DateOnly))
	target := fixture.input["starts_at"].(string)
	containsTarget := func() bool {
		day := readPublicAvailability(t, fixture.anonymous.request(t, http.MethodGet, availabilityPath, nil))
		for _, slot := range day.Slots {
			if slot.Start == target {
				return true
			}
		}
		return false
	}
	if !containsTarget() {
		t.Fatal("expected the time to be offered before booking")
	}
	decodePublicAppointment(t, fixture.post(t, fixture.input))
	if containsTarget() {
		t.Fatal("confirmed appointment was still offered")
	}
}

func TestPublicAppointmentRateLimitCountsValidAttemptsAcrossSlugs(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	invalid := maps.Clone(fixture.input)
	delete(invalid, "expected_price_cents")
	assertScheduleError(t, fixture.post(t, invalid), http.StatusBadRequest, "validation_failed")
	request := fixture.start(t, context.Background(), fixture.input)
	request.Header.Del("Origin")
	assertScheduleError(t, finishScheduleRequest(t, request.Context(), startScheduleRequest(fixture.anonymous.client, request)), http.StatusForbidden, "csrf_failed")
	first := decodePublicAppointment(t, fixture.post(t, fixture.input))
	if !maps.Equal(first, decodePublicAppointment(t, fixture.post(t, fixture.input))) {
		t.Fatal("replay returned a different confirmation")
	}
	for i := 0; i < 8; i++ {
		path := "/api/v1/public/establishments/missing-" + strconv.Itoa(i%2) + "/appointments"
		assertScheduleError(t, fixture.anonymous.request(t, http.MethodPost, path, fixture.input), http.StatusNotFound, "not_found")
	}
	response := fixture.post(t, fixture.input)
	assertAvailabilityNoStore(t, response)
	if response.Header.Get("Retry-After") != "60" {
		t.Fatalf("Retry-After = %q, want 60", response.Header.Get("Retry-After"))
	}
	assertScheduleError(t, response, http.StatusTooManyRequests, "rate_limited")
	fixture.assertPersisted(t, 1, 1, true)
}

func TestPublicAppointmentSerializesConcurrentBookingsAndReplays(t *testing.T) {
	for _, sameOperation := range []bool{false, true} {
		t.Run(map[bool]string{false: "competing booking", true: "replay"}[sameOperation], func(t *testing.T) {
			fixture := newPublicBookingFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			gate, err := integrationPool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer gate.Rollback(context.Background())
			if _, err := gate.Exec(ctx, `SELECT id FROM users WHERE id = $1 FOR UPDATE`, fixture.pair.professionalID); err != nil {
				t.Fatal(err)
			}
			other := maps.Clone(fixture.input)
			if !sameOperation {
				other["operation_key"], other["phone"] = uuid.NewString(), "(11) 0000-0001"
			}
			one := startScheduleRequest(fixture.anonymous.client, fixture.start(t, ctx, fixture.input))
			two := startScheduleRequest(fixture.anonymous.client, fixture.start(t, ctx, other))
			waitForBlockedDatabaseQueryCount(t, ctx, "LockProfessionalUser", 2)
			if err := gate.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			first, second := finishScheduleRequest(t, ctx, one), finishScheduleRequest(t, ctx, two)
			if sameOperation {
				if !maps.Equal(decodePublicAppointment(t, first), decodePublicAppointment(t, second)) {
					t.Fatal("concurrent replay returned a different result")
				}
			} else {
				if first.StatusCode != http.StatusCreated {
					first, second = second, first
				}
				decodePublicAppointment(t, first)
				assertScheduleError(t, second, http.StatusConflict, "slot_unavailable")
			}
			fixture.assertPersisted(t, 1, 1, true)
		})
	}
}

func TestPublicAppointmentObservesBookingChangesAfterTakingWriteLocks(t *testing.T) {
	for _, scenario := range []struct {
		name, query, gateSQL, changeSQL, code string
		status                                int
		gateTarget                            func(availabilityPair) string
	}{
		{"deactivation", "LockProfessionalUser", `SELECT id FROM users WHERE id = $1 FOR UPDATE`, `UPDATE users SET active = false WHERE id = $1`, "not_found", http.StatusNotFound, func(pair availabilityPair) string { return pair.professionalID }},
		{"weekly periods", "LockProfessionalUser", `SELECT id FROM users WHERE id = $1 FOR UPDATE`, `DELETE FROM professional_work_periods WHERE professional_id = $1`, "slot_unavailable", http.StatusConflict, func(pair availabilityPair) string { return pair.professionalID }},
		{"time zone", "LockEstablishmentOperationalWrite", `SELECT id FROM establishments WHERE id = $1 FOR UPDATE`, `UPDATE establishments SET time_zone = 'America/Manaus' WHERE id = $1`, "time_zone_changed", http.StatusConflict, func(pair availabilityPair) string { return pair.establishmentID }},
		{"terms", "LockPublicBookingPair", `SELECT id FROM services WHERE id = $1 FOR UPDATE`, `UPDATE services SET price_cents = 2200 WHERE id = $1`, "terms_changed", http.StatusConflict, func(pair availabilityPair) string { return pair.serviceID }},
		{"association", "LockPublicBookingPair", `SELECT id FROM professional_services WHERE service_id = $1 FOR UPDATE`, `UPDATE professional_services SET active = false WHERE service_id = $1`, "not_found", http.StatusNotFound, func(pair availabilityPair) string { return pair.serviceID }},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture := newPublicBookingFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			gate, err := integrationPool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer gate.Rollback(context.Background())
			target := scenario.gateTarget(fixture.pair)
			if _, err := gate.Exec(ctx, scenario.gateSQL, target); err != nil {
				t.Fatal(err)
			}
			pending := startScheduleRequest(fixture.anonymous.client, fixture.start(t, ctx, fixture.input))
			waitForBlockedDatabaseQuery(t, ctx, scenario.query)
			if _, err := gate.Exec(ctx, scenario.changeSQL, target); err != nil {
				t.Fatal(err)
			}
			if err := gate.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			response := finishScheduleRequest(t, ctx, pending)
			assertScheduleError(t, response, scenario.status, scenario.code)
			fixture.assertPersisted(t, 0, 0, false)
		})
	}
}

func TestPublicAppointmentRechecksTrialAfterWaitingAndBeforeCommitting(t *testing.T) {
	for _, gateCase := range []struct{ name, lockSQL, waitQuery string }{
		{"before slot validation", "LOCK TABLE users IN EXCLUSIVE MODE", "LockProfessionalUser"},
		{"during insertion", "LOCK TABLE clients IN SHARE MODE", "InsertClientIfAbsent"},
	} {
		t.Run(gateCase.name, func(t *testing.T) {
			fixture := newPublicBookingFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			expires := fixture.now.Add(time.Minute)
			expireAvailabilityTrialAt(t, fixture.pair, expires)
			gate, err := integrationPool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer gate.Rollback(context.Background())
			if _, err := gate.Exec(ctx, gateCase.lockSQL); err != nil {
				t.Fatal(err)
			}
			pending := startScheduleRequest(fixture.anonymous.client, fixture.start(t, ctx, fixture.input))
			waitForBlockedDatabaseQuery(t, ctx, gateCase.waitQuery)
			fixture.clock.Store(expires.Unix())
			if err := gate.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			assertScheduleError(t, finishScheduleRequest(t, ctx, pending), http.StatusForbidden, "schedule_unavailable")
			fixture.assertPersisted(t, 0, 0, false)
		})
	}
}

func TestPublicAppointmentObservesBlockCommittedUnderTheProfessionalLock(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	gate, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback(context.Background())
	if _, err := gate.Exec(ctx, `SELECT id FROM users WHERE id = $1 FOR UPDATE`, fixture.pair.professionalID); err != nil {
		t.Fatal(err)
	}
	pending := startScheduleRequest(fixture.anonymous.client, fixture.start(t, ctx, fixture.input))
	waitForBlockedDatabaseQuery(t, ctx, "LockProfessionalUser")
	seedAvailabilityBlock(t, ctx, gate, fixture.pair, fixture.now.Add(20*time.Minute), fixture.now.Add(40*time.Minute), false)
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	assertScheduleError(t, finishScheduleRequest(t, ctx, pending), http.StatusConflict, "slot_unavailable")
	fixture.assertPersisted(t, 0, 0, false)
}

func TestPublicAppointmentIsolatesPairsAndOperationKeysBetweenTenants(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	registration := defaultOwnerRegistration()
	registration.Slug, registration.Email = "another-establishment", "peer@example.test"
	peer := independentClient(t, fixture.owner)
	other := createAvailabilityPair(t, peer, registration, 30, true)
	includeAvailabilityTrialTime(t, other, fixture.now)
	saveSchedule(t, peer, other.professionalID, []api.ProfessionalWorkPeriod{{Weekday: 1, StartTime: "09:00", EndTime: "11:30"}})
	foreign := maps.Clone(fixture.input)
	foreign["professional_id"], foreign["service_id"] = other.professionalID, other.serviceID
	assertScheduleError(t, fixture.post(t, foreign), http.StatusNotFound, "not_found")
	fixture.assertPersisted(t, 0, 0, false)
	first := decodePublicAppointment(t, fixture.post(t, fixture.input))
	otherPath := "/api/v1/public/establishments/" + other.slug + "/appointments"
	second := decodePublicAppointment(t, fixture.anonymous.request(t, http.MethodPost, otherPath, foreign))
	if first["id"] == second["id"] {
		t.Fatal("operation key crossed tenant boundary")
	}
	fixture.assertPersisted(t, 1, 1, true)
	publicBookingFixture{pair: other}.assertPersisted(t, 1, 1, true)
	additional := createServicesProfessional(t, fixture.owner, "Outro profissional", "extra-pro@example.test")
	setProfessionalPair(t, fixture.owner, additional, fixture.pair.serviceID, true)
	saveSchedule(t, fixture.owner, additional, []api.ProfessionalWorkPeriod{{Weekday: 1, StartTime: "09:00", EndTime: "11:30"}})
	sameClient := maps.Clone(fixture.input)
	sameClient["operation_key"], sameClient["professional_id"] = uuid.NewString(), additional
	decodePublicAppointment(t, fixture.post(t, sameClient))
	fixture.assertPersisted(t, 1, 2, true)
}

func TestPublicAppointmentReplayRefusesAReservationCanceledByABlock(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	first := decodePublicAppointment(t, fixture.post(t, fixture.input))
	location, err := time.LoadLocation(saoPauloScheduleZone)
	if err != nil {
		t.Fatal(err)
	}
	path := scheduleBlocksPath(fixture.pair.professionalID)
	block := map[string]any{
		"time_zone": saoPauloScheduleZone, "operation_key": uuid.NewString(),
		"starts_at": fixture.now.Add(15 * time.Minute).In(location).Format(time.RFC3339),
		"ends_at":   fixture.now.Add(45 * time.Minute).In(location).Format(time.RFC3339),
	}
	impact := readBlockImpact(t, fixture.owner.request(t, http.MethodPost, path, block), 1)
	block["impact_confirmation"] = blockImpactConfirmation(impact, "cancel_all", "Ajuste fictício")
	decodeScheduleBlock(t, fixture.owner.request(t, http.MethodPost, path, block), http.StatusCreated)
	assertBlockImpactAppointment(t, uuid.MustParse(first["id"].(string)), "canceled", 1)

	assertScheduleError(t, fixture.post(t, fixture.input), http.StatusConflict, "appointment_not_scheduled")
	changed := maps.Clone(fixture.input)
	changed["name"] = "Outro nome fictício"
	assertScheduleError(t, fixture.post(t, changed), http.StatusConflict, "operation_conflict")
	expireAvailabilityTrialAt(t, fixture.pair, time.Unix(fixture.clock.Load(), 0))
	assertScheduleError(t, fixture.post(t, fixture.input), http.StatusForbidden, "schedule_unavailable")
	fixture.assertPersisted(t, 1, 1, true)
}
