//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	api "barbershop-app/backend/openapi/generated"

	"github.com/google/uuid"
)

const (
	lookupPhone      = "+551100000001"
	otherLookupPhone = "+551100000002"
)

var lookupNow = time.Date(2027, time.February, 1, 12, 0, 0, 0, time.UTC)

func TestPublicAppointmentLookupFiltersTenantPhoneStateAndTimeAfterExpiration(t *testing.T) {
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return lookupNow })
	first := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, true)
	otherRegistration := defaultOwnerRegistration()
	otherRegistration.Slug, otherRegistration.Email = "other-lookup", "other-lookup@example.test"
	other := createAvailabilityPair(t, independentClient(t, app), otherRegistration, 30, true)

	ownClient := seedLookupClient(t, first, lookupPhone)
	otherClient := seedLookupClient(t, other, lookupPhone)
	secondClient := seedLookupClient(t, first, otherLookupPhone)
	seedLookupAppointment(t, first, ownClient, uuid.New(), lookupNow.Add(-30*time.Minute), "scheduled")
	seedLookupAppointment(t, first, ownClient, uuid.New(), lookupNow, "scheduled")
	eligible := uuid.New()
	start := lookupNow.Add(30*time.Minute + time.Microsecond)
	seedLookupAppointment(t, first, ownClient, eligible, start, "scheduled")
	foreign := uuid.New()
	seedLookupAppointment(t, other, otherClient, foreign, start, "scheduled")
	seedLookupAppointment(t, first, secondClient, uuid.New(), start.Add(time.Hour), "scheduled")
	for index, state := range []string{"completed", "canceled", "no_show"} {
		seedLookupAppointment(t, first, ownClient, uuid.New(), start.Add(time.Duration(index)*time.Hour), state)
	}

	runLookupSQL(t, "UPDATE users SET active = false WHERE id = $1", first.professionalID)
	runLookupSQL(t, "UPDATE services SET active = false WHERE id = $1", first.serviceID)
	runLookupSQL(t, "UPDATE professional_services SET active = false WHERE professional_id = $1", first.professionalID)
	expireAvailabilityTrialAt(t, first, lookupNow)
	anonymous := independentClient(t, app)
	for _, phone := range []string{"(11) 0000-0001", "+55 11 0000-0001", "551100000001"} {
		response := anonymous.request(t, http.MethodPost, lookupPath(first.slug), lookupBody(phone, ""))
		assertAvailabilityNoStore(t, response)
		assertStatus(t, response, http.StatusOK)
		var actual map[string]any
		decodeJSON(t, response, &actual)
		expected := map[string]any{"time_zone": defaultOwnerRegistration().TimeZone, "appointments": []any{
			map[string]any{"id": eligible.String(), "service_name": "Serviço", "professional_name": "Profissional", "starts_at": start.Format(time.RFC3339Nano), "version": "0"},
		}}
		if !reflect.DeepEqual(actual, expected) {
			t.Fatalf("lookup projection = %v, want %v", actual, expected)
		}
	}
	page := readLookupPage(t, anonymous.request(t, http.MethodPost, lookupPath(other.slug), lookupBody(lookupPhone, "")))
	if len(page.Appointments) != 1 || page.Appointments[0].Id != foreign {
		t.Fatalf("lookup crossed tenant boundary: %+v", page)
	}
	var name string
	var stored int
	err := integrationPool.QueryRow(t.Context(), `SELECT name,
		(SELECT count(*) FROM appointments WHERE client_id = clients.id)
		FROM clients WHERE id = $1`, ownClient).Scan(&name, &stored)
	if err != nil || name != "Cliente fictício" || stored != 6 {
		t.Fatalf("lookup changed stored history: name=%q appointments=%d err=%v", name, stored, err)
	}
}

func TestPublicAppointmentLookupEmptyResultsStillConsumeQuotaAnd404IsUniform(t *testing.T) {
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return lookupNow })
	pair := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, true)
	seedLookupClient(t, pair, lookupPhone)
	registration := defaultOwnerRegistration()
	registration.Slug, registration.Email = "unpublished-lookup", "unpublished-lookup@example.test"
	unpublished := createAvailabilityPair(t, independentClient(t, app), registration, 30, false)
	anonymous := independentClient(t, app)

	var comparison api.PublicAppointmentLookupResponse
	for _, phone := range []string{lookupPhone, otherLookupPhone} {
		page := readLookupPage(t, anonymous.request(t, http.MethodPost, lookupPath(pair.slug), lookupBody(phone, "")))
		if page.Appointments == nil || len(page.Appointments) != 0 || page.NextCursor != nil {
			t.Fatalf("lookup did not return an empty list: %+v", page)
		}
		if comparison.TimeZone != "" && !reflect.DeepEqual(page, comparison) {
			t.Fatalf("empty responses differ: %+v and %+v", page, comparison)
		}
		comparison = page
	}
	for range 4 {
		readLookupPage(t, anonymous.request(t, http.MethodPost, lookupPath(pair.slug), lookupBody(otherLookupPhone, "")))
	}
	limited := anonymous.request(t, http.MethodPost, lookupPath(pair.slug), lookupBody("(11) 0000-0002", ""))
	assertAvailabilityNoStore(t, limited)
	if wait := limited.Header.Get("Retry-After"); wait != "900" {
		t.Fatalf("Retry-After = %s, want 900", wait)
	}
	assertScheduleError(t, limited, http.StatusTooManyRequests, "rate_limited")

	var message string
	for _, slug := range []string{"missing-lookup", unpublished.slug} {
		response := anonymous.request(t, http.MethodPost, lookupPath(slug), lookupBody(lookupPhone, ""))
		assertAvailabilityNoStore(t, response)
		assertStatus(t, response, http.StatusNotFound)
		var failure api.ErrorResponse
		decodeJSON(t, response, &failure)
		if failure.Code != "not_found" || (message != "" && message != failure.Message) {
			t.Fatalf("nonuniform 404 response: %+v", failure)
		}
		message = failure.Message
	}
	var events int
	err := integrationPool.QueryRow(t.Context(), "SELECT count(*) FROM auth_login_attempts WHERE scope = 'public-appointment-lookup'").Scan(&events)
	// Six empty responses and two 404s each reserve an IP and a phone event.
	if err != nil || events != 16 {
		t.Fatalf("quota counted %d events, want 16 (error %v)", events, err)
	}
}

func TestPublicAppointmentLookupPaginatesTiesAndReusesTheQuota(t *testing.T) {
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return lookupNow })
	pair := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, true)
	secondProfessional := pair
	secondProfessional.professionalID = createServicesProfessional(t, app, "Segundo profissional", "lookup-pro@example.test")
	client := seedLookupClient(t, pair, lookupPhone)
	ids := make([]uuid.UUID, 22)
	for index := range ids {
		ids[index] = uuid.MustParse(fmt.Sprintf("00000000-0000-4000-8000-%012d", index+1))
	}
	for index := range 19 {
		seedLookupAppointment(t, pair, client, ids[index], lookupNow.Add(time.Duration(index+1)*time.Hour), "scheduled")
	}
	tied := lookupNow.Add(20 * time.Hour)
	seedLookupAppointment(t, secondProfessional, client, ids[20], tied, "scheduled")
	seedLookupAppointment(t, pair, client, ids[19], tied, "scheduled")
	seedLookupAppointment(t, pair, client, ids[21], tied.Add(time.Hour), "scheduled")
	anonymous := independentClient(t, app)
	list := func(phone, cursor string) *http.Response {
		return anonymous.request(t, http.MethodPost, lookupPath(pair.slug), lookupBody(phone, cursor))
	}

	first := readLookupPage(t, list(lookupPhone, ""))
	assertLookupIDs(t, first.Appointments, ids[:20])
	if first.NextCursor == nil {
		t.Fatal("missing next cursor")
	}
	cursor := *first.NextCursor
	assertScheduleError(t, list(otherLookupPhone, cursor), http.StatusBadRequest, "validation_failed")
	otherRegistration := defaultOwnerRegistration()
	otherRegistration.Slug, otherRegistration.Email = "other-lookup", "other-lookup@example.test"
	other := createAvailabilityPair(t, independentClient(t, app), otherRegistration, 30, true)
	seedLookupAppointment(t, other, seedLookupClient(t, other, lookupPhone), uuid.New(), tied, "scheduled")
	crossTenant := anonymous.request(t, http.MethodPost, lookupPath(other.slug), lookupBody(lookupPhone, cursor))
	assertScheduleError(t, crossTenant, http.StatusBadRequest, "validation_failed")
	assertScheduleError(t, list(lookupPhone, "x"+cursor[1:]), http.StatusBadRequest, "validation_failed")
	for range 4 {
		next := readLookupPage(t, list("(11) 0000-0001", cursor))
		assertLookupIDs(t, next.Appointments, ids[20:])
		if next.NextCursor != nil {
			t.Fatal("unexpected cursor on the last page")
		}
	}
	assertScheduleError(t, list(lookupPhone, cursor), http.StatusTooManyRequests, "rate_limited")
}

func TestPublicAppointmentLookupKeepsPublicationTimeZoneAndReservationsInOneSnapshot(t *testing.T) {
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return lookupNow })
	pair := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, true)
	id := uuid.New()
	seedLookupAppointment(t, pair, seedLookupClient(t, pair, lookupPhone), id, lookupNow.Add(time.Hour), "scheduled")
	anonymous := independentClient(t, app)

	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	tx, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "LOCK TABLE appointments IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, app.server.URL+lookupPath(pair.slug), strings.NewReader(`{"phone":"`+lookupPhone+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", trustedOrigin)
	responses := startScheduleRequest(anonymous.client, request)
	waitForBlockedDatabaseQuery(t, ctx, "ListPublicAppointmentLookup")

	if _, err := tx.Exec(ctx, "UPDATE establishments SET time_zone = 'America/Manaus', logo_id = NULL WHERE id = $1", pair.establishmentID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "UPDATE appointments SET state = 'canceled' WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	page := readLookupPage(t, finishScheduleRequest(t, ctx, responses))
	assertLookupIDs(t, page.Appointments, []uuid.UUID{id})
	if page.TimeZone != defaultOwnerRegistration().TimeZone {
		t.Fatalf("unexpected time zone in previous snapshot: %s", page.TimeZone)
	}
	assertScheduleError(t, anonymous.request(t, http.MethodPost, lookupPath(pair.slug), lookupBody(lookupPhone, "")), http.StatusNotFound, "not_found")
}

func TestPublicAppointmentLookupRejectsInvalidInputAndUntrustedOriginBeforeQuota(t *testing.T) {
	app := newTestApplication(t)
	anonymous := independentClient(t, app)
	const jsonType = "application/json"
	path := lookupPath("missing-lookup")
	for _, test := range []struct {
		path, contentType, origin, body, code string
		status                                int
		streamed                              bool
	}{
		{path, jsonType, trustedOrigin, `{}`, "validation_failed", http.StatusBadRequest, false},
		{path, jsonType, trustedOrigin, `{"phone":"123"}`, "validation_failed", http.StatusBadRequest, false},
		{path, jsonType, trustedOrigin, `{"phone":null}`, "validation_failed", http.StatusBadRequest, false},
		{path, jsonType, trustedOrigin, `{"phone":"+551100000001","cursor":null}`, "validation_failed", http.StatusBadRequest, false},
		{path, jsonType, trustedOrigin, `{"phone":"+551100000001","unknown":true}`, "validation_failed", http.StatusBadRequest, false},
		{path, jsonType, trustedOrigin, `{"phone":"+551100000001"} {}`, "validation_failed", http.StatusBadRequest, false},
		{path, "text/plain", trustedOrigin, `{"phone":"+551100000001"}`, "validation_failed", http.StatusBadRequest, false},
		{path + "?unexpected=data", jsonType, trustedOrigin, `{"phone":"+551100000001"}`, "validation_failed", http.StatusBadRequest, false},
		{path, jsonType, trustedOrigin, `{"phone":"+551100000001"}` + strings.Repeat(" ", 1024), "request_too_large", http.StatusRequestEntityTooLarge, false},
		{path, jsonType, trustedOrigin, `{"phone":"+551100000001"}` + strings.Repeat(" ", 1024), "request_too_large", http.StatusRequestEntityTooLarge, true},
		{path, jsonType, "https://foreign.example.test", `{"phone":"+551100000001"}`, "csrf_failed", http.StatusForbidden, false},
	} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, app.server.URL+test.path, strings.NewReader(test.body))
		if err != nil {
			t.Fatal(err)
		}
		if test.streamed {
			request.ContentLength = -1
		}
		request.Header.Set("Content-Type", test.contentType)
		request.Header.Set("Origin", test.origin)
		response, err := anonymous.client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = response.Body.Close() })
		assertAvailabilityNoStore(t, response)
		assertScheduleError(t, response, test.status, test.code)
	}
	var attempts int
	if err := integrationPool.QueryRow(t.Context(), "SELECT count(*) FROM auth_login_attempts WHERE scope = 'public-appointment-lookup'").Scan(&attempts); err != nil || attempts != 0 {
		t.Fatalf("invalid requests consumed quota: events=%d err=%v", attempts, err)
	}
}

func lookupPath(slug string) string {
	return "/api/v1/public/establishments/" + slug + "/appointments/lookup"
}

func lookupBody(phone, cursor string) api.PublicAppointmentLookupInput {
	input := api.PublicAppointmentLookupInput{Phone: phone}
	if cursor != "" {
		input.Cursor = &cursor
	}
	return input
}

func readLookupPage(t *testing.T, response *http.Response) api.PublicAppointmentLookupResponse {
	t.Helper()
	assertAvailabilityNoStore(t, response)
	assertStatus(t, response, http.StatusOK)
	var page api.PublicAppointmentLookupResponse
	decoder := json.NewDecoder(response.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&page); err != nil {
		t.Fatal(err)
	}
	return page
}

func assertLookupIDs(t *testing.T, appointments []api.PublicAppointmentLookupItem, want []uuid.UUID) {
	t.Helper()
	var got []uuid.UUID
	for _, appointment := range appointments {
		got = append(got, appointment.Id)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("appointment IDs = %v, want %v", got, want)
	}
}

func seedLookupClient(t *testing.T, pair availabilityPair, phone string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := integrationPool.QueryRow(t.Context(), `INSERT INTO clients (establishment_id, name, normalized_phone)
		VALUES ($1, 'Cliente fictício', $2) RETURNING id`, pair.establishmentID, phone).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func seedLookupAppointment(t *testing.T, pair availabilityPair, clientID, id uuid.UUID, startsAt time.Time, state string) {
	t.Helper()
	runLookupSQL(t, `INSERT INTO appointments (id, establishment_id, client_id, service_id, professional_id,
		starts_at, ends_at, price_cents, duration_minutes, state)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 1000, 30, $8)`,
		id, pair.establishmentID, clientID, pair.serviceID, pair.professionalID, startsAt, startsAt.Add(30*time.Minute), state)
}

func runLookupSQL(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := integrationPool.Exec(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}
