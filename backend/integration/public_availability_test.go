//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"image/color"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	api "barbershop-app/backend/openapi/generated"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestPublicAvailabilityValidatesQueryBeforeResolvingSlug(t *testing.T) {
	app := newTestApplication(t)
	anonymous := independentClient(t, app)
	id := uuid.NewString()
	path := "/api/v1/public/establishments/missing-establishment/availability"
	for _, query := range []string{
		"",
		"?professional_id=" + id + "&date=2027-03-14",
		"?service_id=" + id + "&date=2027-03-14",
		"?service_id=" + id + "&professional_id=" + id,
		"?service_id=" + strings.ReplaceAll(id, "-", "") + "&professional_id=" + id + "&date=2027-03-14",
		"?service_id=invalid&professional_id=" + id + "&date=2027-03-14",
		"?service_id=" + id + "&professional_id=urn:uuid:" + id + "&date=2027-03-14",
		"?service_id=" + id + "&professional_id=invalid&date=2027-03-14",
		"?service_id=" + id + "&professional_id=" + id + "&date=2027-02-29",
		"?service_id=" + id + "&professional_id=" + id + "&date=2027-3-14",
	} {
		response := anonymous.request(t, http.MethodGet, path+query, nil)
		assertAvailabilityNoStore(t, response)
		assertScheduleError(t, response, http.StatusBadRequest, "validation_failed")
	}
	query := "?service_id=" + id + "&professional_id=" + id + "&date=2028-02-29"
	for _, suffix := range []string{"&date=%zz", "&date=2027-02-29", "&service_id=" + id, "&professional_id=" + id} {
		response := anonymous.request(t, http.MethodGet, path+query+suffix, nil)
		assertAvailabilityNoStore(t, response)
		assertScheduleError(t, response, http.StatusBadRequest, "validation_failed")
	}
	for _, validQuery := range []string{query, strings.ReplaceAll(query, id, strings.ToUpper(id))} {
		response := anonymous.request(t, http.MethodGet, path+validQuery, nil)
		assertAvailabilityNoStore(t, response)
		assertScheduleError(t, response, http.StatusNotFound, "not_found")
	}
	for _, request := range []struct{ method, path string }{
		{http.MethodPost, path},
		{http.MethodGet, path + "/extra"},
	} {
		response := anonymous.request(t, request.method, request.path+query, nil)
		if cache := response.Header.Get("Cache-Control"); cache != "" {
			t.Errorf("Cache-Control on %s %s = %q, want absent header", request.method, request.path, cache)
		}
		assertScheduleError(t, response, http.StatusUnauthorized, "authentication_required")
	}
}

func assertAvailabilityNoStore(t *testing.T, response *http.Response) {
	t.Helper()
	if cache := response.Header.Get("Cache-Control"); cache != "no-store" {
		t.Errorf("HTTP %d Cache-Control = %q, want no-store", response.StatusCode, cache)
	}
}

type availabilityPair struct {
	slug, establishmentID, professionalID, serviceID string
}

func (pair availabilityPair) path(date string) string {
	params := url.Values{
		"date": {date}, "professional_id": {pair.professionalID}, "service_id": {pair.serviceID},
	}
	return "/api/v1/public/establishments/" + pair.slug + "/availability?" + params.Encode()
}

func createAvailabilityPair(t *testing.T, app *testApplication, registration ownerRegistration, duration int, publish bool) availabilityPair {
	t.Helper()
	registerAndConfirmOwner(t, app, registration)
	professionalID := createServicesProfessional(t, app, "Profissional", "pro@"+registration.Slug+".example.test")
	response := app.request(t, http.MethodPost, "/api/v1/services", map[string]any{"name": "Serviço", "price_cents": 1000, "duration_minutes": duration})
	assertStatus(t, response, http.StatusCreated)
	var offering offeringRecord
	decodeJSON(t, response, &offering)
	setProfessionalPair(t, app, professionalID, offering.ID, true)
	if publish {
		logo := testLogoPNG(t, color.NRGBA{G: 50, B: 100, A: 255})
		assertStatus(t, uploadLogo(t, app, "logo.png", "image/png", logo, ""), http.StatusNoContent)
	}
	return availabilityPair{
		slug: registration.Slug, establishmentID: authenticatedEstablishmentID(t, app),
		professionalID: professionalID, serviceID: offering.ID,
	}
}

func includeAvailabilityTrialTime(t *testing.T, pair availabilityPair, at time.Time) {
	t.Helper()
	if _, err := integrationPool.Exec(context.Background(), `
		UPDATE establishment_trials SET starts_at=LEAST(starts_at,$1), ends_at=GREATEST(ends_at,$2)
		WHERE establishment_id=$3`, at, at.Add(2*time.Hour), pair.establishmentID); err != nil {
		t.Fatal(err)
	}
}

func expireAvailabilityTrialAt(t *testing.T, pair availabilityPair, at time.Time) {
	t.Helper()
	if _, err := integrationPool.Exec(context.Background(),
		`UPDATE establishment_trials SET starts_at=$1, ends_at=$2 WHERE establishment_id=$3`,
		at.Add(-14*24*time.Hour), at, pair.establishmentID); err != nil {
		t.Fatal(err)
	}
}

type availabilityFixtureExecutor interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func seedAvailabilityBlock(t *testing.T, ctx context.Context, executor availabilityFixtureExecutor, pair availabilityPair, start, end time.Time, cancelled bool) {
	t.Helper()
	tag, err := executor.Exec(ctx, `
		INSERT INTO professional_schedule_blocks
			(establishment_id, professional_id, starts_at, ends_at, reason, operation_key, created_by, cancelled_at, cancelled_by)
		SELECT establishment_id, $1, $2, $3, 'Motivo interno fictício', gen_random_uuid(), owner_user_id,
			CASE WHEN $4 THEN $2::timestamptz END, CASE WHEN $4 THEN owner_user_id END
		FROM establishment_trials WHERE establishment_id=$5`, pair.professionalID, start, end, cancelled, pair.establishmentID)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("seed schedule block: %v, rows %d", err, tag.RowsAffected())
	}
}

func seedAvailabilityAppointment(t *testing.T, pair availabilityPair, start, end time.Time, state string) {
	t.Helper()
	ctx := context.Background()
	var clientID string
	err := integrationPool.QueryRow(ctx, `
		INSERT INTO clients (establishment_id, name, normalized_phone)
		VALUES ($1, 'Cliente fictício', '+551100000000')
		ON CONFLICT (establishment_id, normalized_phone) DO UPDATE SET name = clients.name
		RETURNING id`, pair.establishmentID).Scan(&clientID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = integrationPool.Exec(ctx, `
		INSERT INTO appointments (establishment_id, client_id, service_id, professional_id, starts_at, ends_at,
			price_cents, duration_minutes, state)
		VALUES ($1, $2, $3, $4, $5, $6, 1000, $7, $8)`,
		pair.establishmentID, clientID, pair.serviceID, pair.professionalID, start, end, int(end.Sub(start).Minutes()), state)
	if err != nil {
		t.Fatal(err)
	}
}

type publicAvailabilityResult struct {
	Date  string
	Zone  string
	Slots []availabilitySlotResult
}

type availabilitySlotResult struct {
	Start string `json:"starts_at"`
	End   string `json:"ends_at"`
}

func readPublicAvailability(t *testing.T, response *http.Response) publicAvailabilityResult {
	t.Helper()
	assertStatus(t, response, http.StatusOK)
	assertAvailabilityNoStore(t, response)
	var body map[string]json.RawMessage
	decodeJSON(t, response, &body)
	var result publicAvailabilityResult
	var rawSlots []map[string]json.RawMessage
	if len(body) != 3 || json.Unmarshal(body["date"], &result.Date) != nil ||
		json.Unmarshal(body["time_zone"], &result.Zone) != nil ||
		json.Unmarshal(body["slots"], &rawSlots) != nil || rawSlots == nil {
		t.Fatalf("invalid public availability response: %v", body)
	}
	result.Slots = make([]availabilitySlotResult, 0, len(rawSlots))
	for _, raw := range rawSlots {
		var slot availabilitySlotResult
		if len(raw) != 2 || json.Unmarshal(raw["starts_at"], &slot.Start) != nil || json.Unmarshal(raw["ends_at"], &slot.End) != nil {
			t.Fatalf("slot exposed unexpected fields: %v", raw)
		}
		result.Slots = append(result.Slots, slot)
	}
	return result
}

func assertAvailabilityDay(t *testing.T, response *http.Response, date, zone string, want ...availabilitySlotResult) {
	t.Helper()
	got := readPublicAvailability(t, response)
	if got.Date != date || got.Zone != zone || !slices.Equal(got.Slots, want) {
		t.Fatalf("availability = %+v, want date %s / zone %s / slots %v", got, date, zone, want)
	}
}

func TestPublicAvailabilityUsesDurationBlocksAndLocalBookingWindow(t *testing.T) {
	now := time.Date(2027, time.January, 5, 2, 45, 0, 0, time.UTC) // Monday 23:45 in São Paulo.
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return now })
	registration := defaultOwnerRegistration()
	pair := createAvailabilityPair(t, app, registration, 17, true)
	includeAvailabilityTrialTime(t, pair, now)
	anonymous := independentClient(t, app)
	get := func(date string) *http.Response { return anonymous.request(t, http.MethodGet, pair.path(date), nil) }
	const tomorrow = "2027-01-05"
	assertAvailabilityDay(t, get(tomorrow), tomorrow, registration.TimeZone)

	saveSchedule(t, app, pair.professionalID, []api.ProfessionalWorkPeriod{
		{Weekday: 1, StartTime: "23:45", EndTime: "24:00"},
		{Weekday: 2, StartTime: "00:00", EndTime: "01:30"},
		{Weekday: 3, StartTime: "00:00", EndTime: "01:30"},
	})
	assertStatus(t, app.request(t, http.MethodPatch, "/api/v1/establishment/settings", map[string]int{
		"minimum_booking_notice_minutes": 15, "booking_horizon_days": 1, "customer_change_deadline_minutes": 999,
	}), http.StatusNoContent)
	assertAvailabilityDay(t, get("2027-01-04"), "2027-01-04", registration.TimeZone)
	assertAvailabilityDay(t, get("2027-01-06"), "2027-01-06", registration.TimeZone)
	assertAvailabilityDay(t, get(tomorrow), tomorrow, registration.TimeZone,
		availabilitySlotResult{"2027-01-05T03:00:00Z", "2027-01-05T03:17:00Z"},
		availabilitySlotResult{"2027-01-05T03:15:00Z", "2027-01-05T03:32:00Z"},
		availabilitySlotResult{"2027-01-05T03:30:00Z", "2027-01-05T03:47:00Z"},
		availabilitySlotResult{"2027-01-05T03:45:00Z", "2027-01-05T04:02:00Z"},
		availabilitySlotResult{"2027-01-05T04:00:00Z", "2027-01-05T04:17:00Z"},
	)

	start := now.Add(25 * time.Minute)
	seedAvailabilityBlock(t, context.Background(), integrationPool, pair, start, start.Add(15*time.Minute), false)
	start = now.Add(45 * time.Minute)
	seedAvailabilityBlock(t, context.Background(), integrationPool, pair, start, start.Add(15*time.Minute), true)
	assertAvailabilityDay(t, get(tomorrow), tomorrow, registration.TimeZone,
		availabilitySlotResult{"2027-01-05T03:30:00Z", "2027-01-05T03:47:00Z"},
		availabilitySlotResult{"2027-01-05T03:45:00Z", "2027-01-05T04:02:00Z"},
		availabilitySlotResult{"2027-01-05T04:00:00Z", "2027-01-05T04:17:00Z"},
	)
}

func TestPublicAvailabilityKeepsSlotsThatOnlyTouchOverlappingBlocks(t *testing.T) {
	now := time.Date(2027, time.January, 4, 12, 0, 0, 0, time.UTC)
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return now })
	registration := defaultOwnerRegistration()
	pair := createAvailabilityPair(t, app, registration, 15, true)
	includeAvailabilityTrialTime(t, pair, now)
	saveSchedule(t, app, pair.professionalID, []api.ProfessionalWorkPeriod{{Weekday: 1, StartTime: "09:00", EndTime: "10:15"}})
	for _, block := range []struct{ start, end time.Duration }{
		{15 * time.Minute, 30 * time.Minute},
		{20 * time.Minute, 24 * time.Minute},
		{41 * time.Minute, time.Hour},
	} {
		seedAvailabilityBlock(t, context.Background(), integrationPool, pair, now.Add(block.start), now.Add(block.end), false)
	}

	const date = "2027-01-04"
	anonymous := independentClient(t, app)
	assertAvailabilityDay(t, anonymous.request(t, http.MethodGet, pair.path(date), nil), date, registration.TimeZone,
		availabilitySlotResult{"2027-01-04T12:00:00Z", "2027-01-04T12:15:00Z"},
		availabilitySlotResult{"2027-01-04T13:00:00Z", "2027-01-04T13:15:00Z"},
	)
}

func TestPublicAvailabilityFiltersScheduledAppointmentsByProfessionalAndTenant(t *testing.T) {
	now := time.Date(2027, time.January, 4, 12, 0, 0, 0, time.UTC)
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return now })
	registration := defaultOwnerRegistration()
	pair := createAvailabilityPair(t, app, registration, 15, true)
	includeAvailabilityTrialTime(t, pair, now)
	saveSchedule(t, app, pair.professionalID, []api.ProfessionalWorkPeriod{{Weekday: 1, StartTime: "09:00", EndTime: "10:30"}})
	otherProfessional := pair
	otherProfessional.professionalID = createServicesProfessional(t, app, "Outro profissional", "other-pro@example.test")
	owner := independentClient(t, app)
	registration.Slug, registration.Email = "another-establishment", "peer@example.test"
	otherTenant := createAvailabilityPair(t, owner, registration, 15, false)
	for _, reservation := range []struct {
		pair       availabilityPair
		start, end time.Duration
		state      string
	}{
		{pair, 15 * time.Minute, 30 * time.Minute, "scheduled"},
		{pair, 40 * time.Minute, 50 * time.Minute, "scheduled"},
		{pair, 60 * time.Minute, 75 * time.Minute, "canceled"},
		{otherProfessional, 0, 15 * time.Minute, "scheduled"},
		{otherTenant, 75 * time.Minute, 90 * time.Minute, "scheduled"},
	} {
		seedAvailabilityAppointment(t, reservation.pair, now.Add(reservation.start), now.Add(reservation.end), reservation.state)
	}
	const date = "2027-01-04"
	anonymous := independentClient(t, app)
	assertAvailabilityDay(t, anonymous.request(t, http.MethodGet, pair.path(date), nil), date, registration.TimeZone,
		availabilitySlotResult{"2027-01-04T12:00:00Z", "2027-01-04T12:15:00Z"},
		availabilitySlotResult{"2027-01-04T13:00:00Z", "2027-01-04T13:15:00Z"},
		availabilitySlotResult{"2027-01-04T13:15:00Z", "2027-01-04T13:30:00Z"},
	)
}

func TestPublicAvailabilityOmitsOnlyUnrepresentableIntervals(t *testing.T) {
	now := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return now })
	registration := defaultOwnerRegistration()
	registration.TimeZone = "UTC"
	pair := createAvailabilityPair(t, app, registration, 30, true)
	includeAvailabilityTrialTime(t, pair, now)
	saveSchedule(t, app, pair.professionalID, []api.ProfessionalWorkPeriod{
		{Weekday: 5, StartTime: "23:00", EndTime: "24:00"},
		{Weekday: 6, StartTime: "00:00", EndTime: "00:30"},
	})
	const date = "9999-12-31"
	anonymous := independentClient(t, app)
	assertAvailabilityDay(t, anonymous.request(t, http.MethodGet, pair.path(date), nil), date, "UTC",
		availabilitySlotResult{"9999-12-31T23:00:00Z", "9999-12-31T23:30:00Z"},
		availabilitySlotResult{"9999-12-31T23:15:00Z", "9999-12-31T23:45:00Z"},
	)
}

func TestPublicAvailabilityReadsBlocksOnTheSecondFollowingDate(t *testing.T) {
	now := time.Date(2027, time.March, 13, 15, 0, 0, 0, time.UTC)
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return now })
	registration := defaultOwnerRegistration()
	registration.TimeZone = "America/New_York"
	pair := createAvailabilityPair(t, app, registration, 1440, true)
	includeAvailabilityTrialTime(t, pair, now)
	saveSchedule(t, app, pair.professionalID, []api.ProfessionalWorkPeriod{
		{Weekday: 6, StartTime: "23:45", EndTime: "24:00"},
		{Weekday: 7, StartTime: "00:00", EndTime: "24:00"},
		{Weekday: 1, StartTime: "00:00", EndTime: "00:45"},
	})
	const date = "2027-03-13"
	anonymous := independentClient(t, app)
	assertAvailabilityDay(t, anonymous.request(t, http.MethodGet, pair.path(date), nil), date, registration.TimeZone,
		availabilitySlotResult{"2027-03-14T04:45:00Z", "2027-03-15T04:45:00Z"},
	)
	start := time.Date(2027, time.March, 15, 4, 15, 0, 0, time.UTC)
	seedAvailabilityBlock(t, context.Background(), integrationPool, pair, start, start.Add(15*time.Minute), false)
	assertAvailabilityDay(t, anonymous.request(t, http.MethodGet, pair.path(date), nil), date, registration.TimeZone)
}

func TestPublicAvailabilityChecksPublicationAndPairBeforeTrial(t *testing.T) {
	now := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return now })
	registration := defaultOwnerRegistration()
	pair := createAvailabilityPair(t, app, registration, 30, true)
	includeAvailabilityTrialTime(t, pair, now)

	peer := independentClient(t, app)
	registration.Slug, registration.Email = "another-establishment", "peer@example.test"
	foreign := createAvailabilityPair(t, peer, registration, 30, false)
	anonymous := independentClient(t, app)
	const date = "2027-01-02"
	get := func(target availabilityPair) *http.Response {
		return anonymous.request(t, http.MethodGet, target.path(date), nil)
	}
	missing := pair
	missing.slug = "missing-establishment"
	readNotFound := func(target availabilityPair) api.ErrorResponse {
		t.Helper()
		response := get(target)
		assertStatus(t, response, http.StatusNotFound)
		var failure api.ErrorResponse
		decodeJSON(t, response, &failure)
		if failure.Code != "not_found" || failure.RequestId == "" || failure.Fields != nil {
			t.Fatalf("invalid not-found response: %+v", failure)
		}
		return failure
	}
	baseline := readNotFound(missing)
	assertSameNotFound := func(target availabilityPair) {
		t.Helper()
		if got := readNotFound(target); got.Message != baseline.Message {
			t.Fatalf("not-found message differs: %q, want %q", got.Message, baseline.Message)
		}
	}
	assertSameNotFound(foreign)
	for _, slug := range []string{"admin", "Invalid"} {
		target := pair
		target.slug = slug
		assertSameNotFound(target)
	}
	foreignService, foreignProfessional, unknownService := pair, pair, pair
	foreignPair := foreign
	foreignPair.slug = pair.slug
	foreignService.serviceID = foreign.serviceID
	foreignProfessional.professionalID = foreign.professionalID
	unknownService.serviceID = uuid.NewString()
	for _, target := range []availabilityPair{foreignService, foreignProfessional, foreignPair, unknownService} {
		assertSameNotFound(target)
	}

	setProfessionalPair(t, app, pair.professionalID, pair.serviceID, false)
	assertSameNotFound(pair)
	setProfessionalPair(t, app, pair.professionalID, pair.serviceID, true)
	serviceStatus := "/api/v1/services/" + pair.serviceID + "/status"
	assertStatus(t, app.request(t, http.MethodPut, serviceStatus, map[string]bool{"active": false}), http.StatusOK)
	assertSameNotFound(pair)
	assertStatus(t, app.request(t, http.MethodPut, serviceStatus, map[string]bool{"active": true}), http.StatusOK)
	deactivateManagementProfessional(t, app, pair.professionalID)
	assertSameNotFound(pair)
	assertStatus(t, app.request(t, http.MethodPost, "/api/v1/professionals/"+pair.professionalID+"/reactivation",
		map[string]string{"temporary_password": "outra-senha"}), http.StatusOK)
	assertAvailabilityDay(t, get(pair), date, registration.TimeZone)

	expireAvailabilityTrialAt(t, pair, now)
	for _, target := range []availabilityPair{foreignService, foreignProfessional, foreignPair, unknownService} {
		assertSameNotFound(target)
	}
	assertScheduleError(t, get(pair), http.StatusForbidden, "schedule_unavailable")
	profile := "/api/v1/public/establishments/" + pair.slug
	assertStatus(t, anonymous.request(t, http.MethodGet, profile, nil), http.StatusOK)

	if _, err := integrationPool.Exec(context.Background(), `DELETE FROM establishment_trials WHERE establishment_id=$1`, pair.establishmentID); err != nil {
		t.Fatal(err)
	}
	assertScheduleError(t, get(pair), http.StatusForbidden, "schedule_unavailable")
}

func TestPublicAvailabilityKeepsTimeZoneAndFirstBlockInOneSnapshot(t *testing.T) {
	now := time.Date(2027, time.January, 3, 15, 0, 0, 0, time.UTC)
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return now })
	registration := defaultOwnerRegistration()
	pair := createAvailabilityPair(t, app, registration, 30, true)
	includeAvailabilityTrialTime(t, pair, now)
	saveSchedule(t, app, pair.professionalID, []api.ProfessionalWorkPeriod{{Weekday: 1, StartTime: "09:00", EndTime: "09:30"}})
	anonymous := independentClient(t, app)

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	tx, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "LOCK TABLE professional_schedule_blocks IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	const date = "2027-01-04"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, app.server.URL+pair.path(date), nil)
	if err != nil {
		t.Fatal(err)
	}
	responses := startScheduleRequest(anonymous.client, request)
	waitForBlockedDatabaseQuery(t, ctx, "ListUnblockedPublicAvailabilityCandidates")

	// The read has resolved the old time zone. Update it before committing the
	// first block, whose interval overlaps the local slot in either zone.
	const newZone = "America/Manaus"
	assertStatus(t, app.request(t, http.MethodPatch, "/api/v1/establishment/settings", map[string]string{"time_zone": newZone}), http.StatusNoContent)
	start := time.Date(2027, time.January, 4, 12, 0, 0, 0, time.UTC)
	seedAvailabilityBlock(t, ctx, tx, pair, start, start.Add(90*time.Minute), false)
	if _, err := tx.Exec(ctx, `UPDATE establishments SET operational_data_started_at=now() WHERE id=$1`, pair.establishmentID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	assertAvailabilityDay(t, finishScheduleRequest(t, ctx, responses), date, registration.TimeZone,
		availabilitySlotResult{"2027-01-04T12:00:00Z", "2027-01-04T12:30:00Z"},
	)
	assertAvailabilityDay(t, anonymous.request(t, http.MethodGet, pair.path(date), nil), date, newZone)
}

func TestPublicAvailabilityAtomicallyLimitsOneIPAcrossSlugs(t *testing.T) {
	now := time.Date(2027, time.January, 3, 15, 0, 0, 0, time.UTC)
	var clock atomic.Int64
	clock.Store(now.UnixNano())
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return time.Unix(0, clock.Load()) })
	registration := defaultOwnerRegistration()
	first := createAvailabilityPair(t, app, registration, 30, true)
	includeAvailabilityTrialTime(t, first, now)
	peer := independentClient(t, app)
	registration.Slug, registration.Email = "another-establishment", "peer@example.test"
	second := createAvailabilityPair(t, peer, registration, 30, true)
	expireAvailabilityTrialAt(t, second, now.Add(-time.Minute))

	const date = "2027-01-04"
	ineligible := first
	ineligible.serviceID = second.serviceID
	paths := []string{first.path(date), second.path(date), ineligible.path(date)}
	client := &http.Client{Transport: app.client.Transport, Timeout: 15 * time.Second}
	const requests = 72
	counts := make(map[int]int)
	// Isolate the per-IP quota from the instance's queue limit.
	concurrency := max(2, int(integrationPool.Config().MaxConns)/2)
	for offset := 0; offset < requests; offset += concurrency {
		waveSize := min(concurrency, requests-offset)
		start := make(chan struct{})
		results := make(chan scheduleRequestResult, waveSize)
		for index := range waveSize {
			go func(path string) {
				<-start
				response, err := client.Get(app.server.URL + path)
				results <- scheduleRequestResult{response, err}
			}(paths[(offset+index)%len(paths)])
		}
		close(start)

		for range waveSize {
			result := <-results
			if result.err != nil {
				t.Fatal(result.err)
			}
			response := result.response
			counts[response.StatusCode]++
			switch response.StatusCode {
			case http.StatusOK:
				_ = response.Body.Close()
			case http.StatusNotFound:
				assertScheduleError(t, response, http.StatusNotFound, "not_found")
			case http.StatusForbidden:
				assertScheduleError(t, response, http.StatusForbidden, "schedule_unavailable")
			case http.StatusTooManyRequests:
				if retry := response.Header.Get("Retry-After"); retry != "60" {
					t.Errorf("Retry-After = %q, want 60", retry)
				}
				assertScheduleError(t, response, http.StatusTooManyRequests, "rate_limited")
			default:
				assertStatus(t, response, http.StatusOK)
			}
		}
	}

	for _, status := range []int{http.StatusOK, http.StatusNotFound, http.StatusForbidden} {
		if counts[status] == 0 {
			t.Fatalf("no admitted query returned %d; counts %v", status, counts)
		}
	}
	if counts[http.StatusTooManyRequests] != requests-60 {
		t.Fatalf("responses = %v, want 60 admitted and %d rate limited", counts, requests-60)
	}

	anonymous := independentClient(t, app)
	assertScheduleError(t, anonymous.request(t, http.MethodGet, strings.Replace(paths[0], date, "2027-02-29", 1), nil),
		http.StatusBadRequest, "validation_failed")
	assertScheduleError(t, anonymous.request(t, http.MethodGet, strings.Replace(paths[0], first.serviceID, "invalid", 1), nil),
		http.StatusBadRequest, "validation_failed")
	assertScheduleError(t, anonymous.request(t, http.MethodGet, paths[0]+"&date=2027-02-29", nil),
		http.StatusBadRequest, "validation_failed")
	clock.Store(now.Add(59*time.Second + 500*time.Millisecond).UnixNano())
	denied := anonymous.request(t, http.MethodGet, paths[0], nil)
	if retry := denied.Header.Get("Retry-After"); retry != "1" {
		t.Errorf("Retry-After near the window boundary = %q, want 1", retry)
	}
	assertScheduleError(t, denied, http.StatusTooManyRequests, "rate_limited")

	var recorded, distinctKeys int
	if err := integrationPool.QueryRow(context.Background(), `
		SELECT count(*), count(DISTINCT key_hash) FROM auth_login_attempts WHERE scope='public-availability' AND dimension='ip'
	`).Scan(&recorded, &distinctKeys); err != nil || recorded != 60 || distinctKeys != 1 {
		t.Fatalf("quota events = %d for %d keys, error %v", recorded, distinctKeys, err)
	}
	clock.Store(now.Add(time.Minute).UnixNano())
	assertAvailabilityDay(t, anonymous.request(t, http.MethodGet, paths[0], nil), date, registration.TimeZone)
}

func TestPublicAvailabilityCancelsDatabaseWaitAtDeadline(t *testing.T) {
	app := newTestApplication(t)
	anonymous := independentClient(t, app)
	pair := availabilityPair{slug: "missing-establishment", professionalID: uuid.NewString(), serviceID: uuid.NewString()}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "LOCK TABLE auth_login_attempts IN SHARE MODE"); err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, app.server.URL+pair.path("2027-01-04"), nil)
	if err != nil {
		t.Fatal(err)
	}
	responses := startScheduleRequest(anonymous.client, request)
	waitForBlockedDatabaseQuery(t, ctx, "auth_login_attempts")
	response := finishScheduleRequest(t, ctx, responses)
	assertAvailabilityNoStore(t, response)
	assertScheduleError(t, response, http.StatusServiceUnavailable, "availability_busy")

	var count int
	err = tx.QueryRow(ctx, "SELECT count(*) FROM auth_login_attempts WHERE scope = 'public-availability'").Scan(&count)
	if err != nil || count != 0 {
		t.Fatalf("quota events after timeout = %d, error %v", count, err)
	}
}

func TestPublicAvailabilityUsesDecisionTimeWhenQuotaOpensDuringRead(t *testing.T) {
	startedAt := time.Date(2027, time.January, 3, 15, 0, 0, 0, time.UTC)
	var clock atomic.Int64
	clock.Store(startedAt.UnixNano())
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return time.Unix(0, clock.Load()) })
	anonymous := independentClient(t, app)
	pair := availabilityPair{slug: "missing-establishment", professionalID: uuid.NewString(), serviceID: uuid.NewString()}
	path := pair.path("2027-01-04")
	for range 60 {
		assertScheduleError(t, anonymous.request(t, http.MethodGet, path, nil), http.StatusNotFound, "not_found")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	tx, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "LOCK TABLE auth_login_attempts IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	clock.Store(startedAt.Add(59 * time.Second).UnixNano())
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, app.server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	response := startScheduleRequest(anonymous.client, request)
	waitForBlockedDatabaseQuery(t, ctx, "ListRateLimitEventsSince")
	clock.Store(startedAt.Add(time.Minute).UnixNano())
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	denied := finishScheduleRequest(t, ctx, response)
	if retry := denied.Header.Get("Retry-After"); retry != "1" {
		t.Errorf("Retry-After = %q, want 1", retry)
	}
	assertScheduleError(t, denied, http.StatusTooManyRequests, "rate_limited")
	assertScheduleError(t, anonymous.request(t, http.MethodGet, path, nil), http.StatusNotFound, "not_found")
}

func TestPublicAvailabilityEvaluatesTrialAndBookingWindowAfterWaiting(t *testing.T) {
	for _, scenario := range []struct {
		name         string
		lock         string
		query        string
		trialExpires bool
	}{
		{"slot starts while waiting for admission", "LOCK TABLE auth_login_attempts IN SHARE MODE", "auth_login_attempts", false},
		{"trial expires while waiting for admission", "LOCK TABLE auth_login_attempts IN SHARE MODE", "auth_login_attempts", true},
		{"slot starts while reading entitlements", "LOCK TABLE establishment_trials IN ACCESS EXCLUSIVE MODE", "GetEstablishmentAccessWindows", false},
		{"trial expires while reading entitlements", "LOCK TABLE establishment_trials IN ACCESS EXCLUSIVE MODE", "GetEstablishmentAccessWindows", true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			startedAt := time.Date(2027, time.January, 4, 12, 0, 0, 0, time.UTC)
			resumedAt := startedAt.Add(time.Second)
			var clock atomic.Int64
			clock.Store(startedAt.UnixNano())
			app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return time.Unix(0, clock.Load()) })
			registration := defaultOwnerRegistration()
			pair := createAvailabilityPair(t, app, registration, 30, true)
			includeAvailabilityTrialTime(t, pair, startedAt)
			saveSchedule(t, app, pair.professionalID, []api.ProfessionalWorkPeriod{{Weekday: 1, StartTime: "09:00", EndTime: "09:30"}})
			if scenario.trialExpires {
				expireAvailabilityTrialAt(t, pair, resumedAt)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			tx, err := integrationPool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if _, err := tx.Exec(ctx, scenario.lock); err != nil {
				t.Fatal(err)
			}
			const date = "2027-01-04"
			request, err := http.NewRequestWithContext(ctx, http.MethodGet, app.server.URL+pair.path(date), nil)
			if err != nil {
				t.Fatal(err)
			}
			responses := startScheduleRequest(independentClient(t, app).client, request)
			waitForBlockedDatabaseQuery(t, ctx, scenario.query)
			clock.Store(resumedAt.UnixNano())
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			response := finishScheduleRequest(t, ctx, responses)
			if scenario.trialExpires {
				assertScheduleError(t, response, http.StatusForbidden, "schedule_unavailable")
				return
			}
			assertAvailabilityDay(t, response, date, registration.TimeZone)
		})
	}
}

func TestPublicAvailabilityTimesQuotaAfterKeyLockAndBeforeWrite(t *testing.T) {
	startedAt := time.Date(2027, time.January, 3, 15, 0, 0, 0, time.UTC)
	resumedAt := startedAt.Add(time.Second)
	var clock atomic.Int64
	clock.Store(startedAt.UnixNano())
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return time.Unix(0, clock.Load()) })
	anonymous := independentClient(t, app)
	pair := availabilityPair{slug: "missing-establishment", professionalID: uuid.NewString(), serviceID: uuid.NewString()}
	path := pair.path("2027-01-04")

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	tx, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// The first request holds the key while waiting to insert its event.
	if _, err := tx.Exec(ctx, "LOCK TABLE auth_login_attempts IN SHARE MODE"); err != nil {
		t.Fatal(err)
	}
	startRequest := func() <-chan scheduleRequestResult {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, app.server.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		return startScheduleRequest(anonymous.client, request)
	}
	first := startRequest()
	waitForBlockedDatabaseQuery(t, ctx, "RecordRateLimitEvent")
	second := startRequest()
	waitForBlockedDatabaseQuery(t, ctx, "pg_advisory_xact_lock")
	clock.Store(resumedAt.UnixNano())
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	assertScheduleError(t, finishScheduleRequest(t, ctx, first), http.StatusNotFound, "not_found")
	assertScheduleError(t, finishScheduleRequest(t, ctx, second), http.StatusNotFound, "not_found")

	var count int
	var firstDecision, secondDecision time.Time
	err = integrationPool.QueryRow(ctx, `
		SELECT count(*), min(attempted_at), max(attempted_at)
		FROM auth_login_attempts WHERE scope = 'public-availability'
	`).Scan(&count, &firstDecision, &secondDecision)
	if err != nil || count != 2 || !firstDecision.Equal(startedAt) || !secondDecision.Equal(resumedAt) {
		t.Fatalf("quota events = %d at %v and %v, want 2 at %v and %v, error %v", count, firstDecision, secondDecision, startedAt, resumedAt, err)
	}
}
