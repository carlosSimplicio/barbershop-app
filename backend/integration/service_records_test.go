//go:build integration

package integration_test

import (
	"net/http"
	"reflect"
	"strconv"
	"testing"
	"time"

	api "barbershop-app/backend/openapi/generated"

	"github.com/google/uuid"
)

const serviceRecordsPath = "/api/v1/service-records"

func readServiceRecords(t *testing.T, app *testApplication, query string) api.ServiceRecordsResponse {
	t.Helper()
	response := app.request(t, http.MethodGet, serviceRecordsPath+"?"+query, nil)
	assertStatus(t, response, http.StatusOK)
	assertAvailabilityNoStore(t, response)
	var page api.ServiceRecordsResponse
	decodeJSON(t, response, &page)
	if page.ServiceRecords == nil {
		t.Fatalf("service records omitted an empty list: %+v", page)
	}
	return page
}

func serviceRecordIDs(page api.ServiceRecordsResponse) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(page.ServiceRecords))
	for _, record := range page.ServiceRecords {
		ids = append(ids, record.Id)
	}
	return ids
}

func assertServiceRecordsSummary(t *testing.T, page api.ServiceRecordsResponse, count, revenue, commission, average int64) {
	t.Helper()
	want := api.ServiceRecordsSummary{CompletedCount: count, RevenueCents: revenue, CommissionCents: commission, AverageTicketCents: average}
	if page.Summary != want {
		t.Fatalf("summary = %+v, want %+v", page.Summary, want)
	}
}

func assertServiceRecordsFieldError(t *testing.T, response *http.Response, field, code string) {
	t.Helper()
	assertStatus(t, response, http.StatusBadRequest)
	var failure api.ErrorResponse
	decodeJSON(t, response, &failure)
	if failure.Code != "validation_failed" || failure.Fields == nil || len(*failure.Fields) != 1 ||
		(*failure.Fields)[0].Field != field || (*failure.Fields)[0].Code != code {
		t.Fatalf("unexpected validation failure: %+v", failure)
	}
}

func TestServiceRecordsListOwnRecordsAndCountOnlyValidOnes(t *testing.T) {
	fixture, completedAt := newCompletedFixture(t, commissionBody("percentage", "rate_basis_points", 1000))
	professional := agendaProfessional(t, fixture.owner, "pro@"+fixture.pair.slug+".example.test")
	colleague := createServicesProfessional(t, fixture.owner, "Outra profissional", "outra-financeiro@example.test")

	// Correcting the value keeps the record in the period of its completion.
	fixture.clock.Store(completedAt.Add(30 * time.Minute).Unix())
	readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, completionCorrectionPath(fixture.appointmentID),
		completionCorrectionInput("1", 800, "cash")))
	freeBody := walkInBody(fixture.publicBookingFixture, fixture.now.Add(-24*time.Hour), map[string]any{"charged_amount_cents": 0})
	delete(freeBody, "payment_method")
	free := decodeWalkIn(t, fixture.owner.request(t, http.MethodPost, walkInPath, freeBody), http.StatusCreated).WalkIn
	voided := decodeWalkIn(t, fixture.owner.request(t, http.MethodPost, walkInPath, walkInBody(fixture.publicBookingFixture, fixture.now, map[string]any{
		"client": map[string]any{"name": "Cliente fictício avulso", "phone": "(11) 0000-0001"},
	})), http.StatusCreated).WalkIn
	assertStatus(t, fixture.owner.request(t, http.MethodPost, walkInActionPath(voided.Id, "void"), completionVoidInput(voided.Version)), http.StatusOK)
	colleagueRecord := uuid.New()
	seedWalkIn(t, fixture.pair, colleagueRecord, colleague, fixture.now.Add(-2*time.Hour))

	// The default period runs from the first day of the month to today in the establishment's zone.
	own := readServiceRecords(t, professional, "")
	if own.StartDate.Format(time.DateOnly) != "2027-01-01" || own.EndDate.Format(time.DateOnly) != "2027-01-04" ||
		own.TimeZone != saoPauloScheduleZone || own.HasMore || own.Offset != 0 || own.Limit != 20 {
		t.Fatalf("unexpected page: %+v", own)
	}
	if ids := serviceRecordIDs(own); len(ids) != 3 || ids[1] != voided.Id || ids[2] != free.Id {
		t.Fatalf("records = %v, want the appointment record, then %s and %s", ids, voided.Id, free.Id)
	}
	// Voided values stay visible but leave the totals; free services count with zero revenue.
	assertServiceRecordsSummary(t, own, 2, 800, 80, 400)

	appointmentRecord := own.ServiceRecords[0]
	if appointmentRecord.AppointmentId == nil || *appointmentRecord.AppointmentId != fixture.appointmentID ||
		appointmentRecord.ChargedAmountCents != 800 || appointmentRecord.CommissionAmountCents != 80 ||
		appointmentRecord.PaymentMethod == nil || *appointmentRecord.PaymentMethod != "cash" ||
		!appointmentRecord.CompletedAt.Equal(completedAt) || !appointmentRecord.OccurredAt.Equal(fixture.now.Add(15*time.Minute)) ||
		appointmentRecord.ClientName == nil || *appointmentRecord.ClientName != "Cliente fictício" || appointmentRecord.VoidedAt != nil {
		t.Fatalf("unexpected appointment record: %+v", appointmentRecord)
	}
	voidedRecord, freeRecord := own.ServiceRecords[1], own.ServiceRecords[2]
	if voidedRecord.AppointmentId != nil || voidedRecord.VoidedAt == nil || voidedRecord.ChargedAmountCents != 1000 ||
		voidedRecord.ClientName == nil || *voidedRecord.ClientName != "Cliente fictício avulso" {
		t.Fatalf("unexpected voided record: %+v", voidedRecord)
	}
	if freeRecord.ChargedAmountCents != 0 || freeRecord.PaymentMethod != nil || freeRecord.ClientName != nil ||
		freeRecord.ServiceId.String() != fixture.pair.serviceID || freeRecord.ProfessionalId.String() != fixture.pair.professionalID {
		t.Fatalf("unexpected free record: %+v", freeRecord)
	}
	if named := readServiceRecords(t, professional, "professional_id="+fixture.pair.professionalID); !reflect.DeepEqual(named, own) {
		t.Fatalf("naming oneself changed the result: %+v", named)
	}
	assertScheduleError(t, professional.request(t, http.MethodGet, serviceRecordsPath+"?professional_id="+colleague, nil), http.StatusForbidden, "forbidden")

	all := readServiceRecords(t, fixture.owner, "")
	if len(all.ServiceRecords) != 4 || all.ServiceRecords[2].Id != colleagueRecord {
		t.Fatalf("owner did not read the whole establishment: %+v", all.ServiceRecords)
	}
	assertServiceRecordsSummary(t, all, 3, 1800, 180, 600)
	filtered := readServiceRecords(t, fixture.owner, "professional_id="+colleague)
	if !reflect.DeepEqual(serviceRecordIDs(filtered), []uuid.UUID{colleagueRecord}) {
		t.Fatalf("owner filter returned %+v", filtered.ServiceRecords)
	}
	assertServiceRecordsSummary(t, filtered, 1, 1000, 100, 1000)

	// Deactivation keeps the professional's history available to the owner.
	assertStatus(t, fixture.owner.request(t, http.MethodPost, "/api/v1/professionals/"+colleague+"/deactivation", nil), http.StatusOK)
	if inactive := readServiceRecords(t, fixture.owner, "professional_id="+colleague); !reflect.DeepEqual(inactive, filtered) {
		t.Fatalf("inactive professional filter returned %+v, want %+v", inactive, filtered)
	}
}

func TestServiceRecordsRecognizeACorrectionToCompletedWhenItHappens(t *testing.T) {
	fixture, completedAt := newCompletedFixture(t, commissionBody("percentage", "rate_basis_points", 1000))
	path := operationalCorrectionPath(fixture.appointmentID)
	fixture.clock.Store(completedAt.Add(time.Hour).Unix())
	readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, correctionInput("1", "canceled")))
	returnedAt := time.Date(2027, time.February, 1, 15, 0, 0, 0, time.UTC)
	includeAvailabilityTrialTime(t, fixture.pair, returnedAt)
	fixture.clock.Store(returnedAt.Unix())
	readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, path, map[string]any{
		"version": "2", "target_state": "completed", "reason": "Cliente compareceu", "charged_amount_cents": 600, "payment_method": "cash",
	}))

	january := readServiceRecords(t, fixture.owner, "start_date=2027-01-01&end_date=2027-01-31")
	if len(january.ServiceRecords) != 1 || january.ServiceRecords[0].VoidedAt == nil || !january.ServiceRecords[0].CompletedAt.Equal(completedAt) {
		t.Fatalf("unexpected January records: %+v", january.ServiceRecords)
	}
	assertServiceRecordsSummary(t, january, 0, 0, 0, 0)
	february := readServiceRecords(t, fixture.owner, "start_date=2027-02-01&end_date=2027-02-28")
	if len(february.ServiceRecords) != 1 || february.ServiceRecords[0].VoidedAt != nil || !february.ServiceRecords[0].CompletedAt.Equal(returnedAt) ||
		*february.ServiceRecords[0].AppointmentId != fixture.appointmentID {
		t.Fatalf("unexpected February records: %+v", february.ServiceRecords)
	}
	assertServiceRecordsSummary(t, february, 1, 600, 60, 600)
}

func TestServiceRecordsUseCivilDatesAndStableOrder(t *testing.T) {
	now := time.Date(2027, time.January, 4, 12, 0, 0, 0, time.UTC)
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return now })
	pair := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, true)
	id := func(position int) uuid.UUID {
		return uuid.MustParse("00000000-0000-4000-8000-00000000000" + strconv.Itoa(position))
	}
	localMidnight := time.Date(2027, time.January, 1, 3, 0, 0, 0, time.UTC)
	tie := time.Date(2027, time.January, 15, 12, 0, 0, 0, time.UTC)
	nextMonth := time.Date(2027, time.February, 1, 3, 0, 0, 0, time.UTC)
	for position, at := range map[int]time.Time{
		1: localMidnight.Add(-time.Second), 2: localMidnight, 3: tie, 4: tie, 5: nextMonth.Add(-time.Second), 6: nextMonth,
	} {
		seedWalkIn(t, pair, id(position), pair.professionalID, at)
	}

	var collected []uuid.UUID
	for offset := 0; offset < 4; offset += 2 {
		page := readServiceRecords(t, app, "start_date=2027-01-01&end_date=2027-01-31&limit=2&offset="+strconv.Itoa(offset))
		if page.HasMore != (offset == 0) || page.Offset != offset || page.Limit != 2 {
			t.Fatalf("offset %d: unexpected page %+v", offset, page)
		}
		// The indicators always describe the whole period, not the page.
		assertServiceRecordsSummary(t, page, 4, 4000, 400, 1000)
		collected = append(collected, serviceRecordIDs(page)...)
	}
	if want := []uuid.UUID{id(5), id(4), id(3), id(2)}; !reflect.DeepEqual(collected, want) {
		t.Fatalf("records = %v, want %v", collected, want)
	}
	if page := readServiceRecords(t, app, "start_date=2026-12-31&end_date=2026-12-31"); !reflect.DeepEqual(serviceRecordIDs(page), []uuid.UUID{id(1)}) {
		t.Fatalf("previous day returned %v", serviceRecordIDs(page))
	}
	if page := readServiceRecords(t, app, ""); !reflect.DeepEqual(serviceRecordIDs(page), []uuid.UUID{id(2)}) {
		t.Fatalf("default period returned %v", serviceRecordIDs(page))
	}

	// Clocks in São Paulo went back from 00:00 to 23:00 when daylight saving time ended on 2018-02-18.
	repeated := time.Date(2018, time.February, 18, 1, 30, 0, 0, time.UTC)
	seedWalkIn(t, pair, id(7), pair.professionalID, repeated)
	seedWalkIn(t, pair, id(8), pair.professionalID, repeated.Add(time.Hour))
	seedWalkIn(t, pair, id(9), pair.professionalID, repeated.Add(90*time.Minute))
	if page := readServiceRecords(t, app, "start_date=2018-02-17&end_date=2018-02-17"); !reflect.DeepEqual(serviceRecordIDs(page), []uuid.UUID{id(8), id(7)}) {
		t.Fatalf("repeated midnight returned %v", serviceRecordIDs(page))
	}

	// Read-only access keeps the query available.
	expireAvailabilityTrialAt(t, pair, now.Add(-time.Hour))
	if page := readServiceRecords(t, app, "start_date=2027-01-01&end_date=2027-01-31"); page.Summary.CompletedCount != 4 {
		t.Fatalf("expired access changed the result: %+v", page.Summary)
	}

	foreign := independentClient(t, app)
	registration := defaultOwnerRegistration()
	registration.Slug, registration.Email = "financeiro-vizinho", "financeiro-vizinho@example.test"
	registerAndConfirmOwner(t, foreign, registration)
	for _, query := range []string{"start_date=2027-01-01&end_date=2027-01-31", "start_date=2027-01-01&end_date=2027-01-31&professional_id=" + pair.professionalID} {
		page := readServiceRecords(t, foreign, query)
		if len(page.ServiceRecords) != 0 {
			t.Fatalf("records crossed establishments: %+v", page.ServiceRecords)
		}
		assertServiceRecordsSummary(t, page, 0, 0, 0, 0)
	}
	assertStatus(t, independentClient(t, app).request(t, http.MethodGet, serviceRecordsPath, nil), http.StatusUnauthorized)
}

func TestServiceRecordsRejectInvalidPeriods(t *testing.T) {
	app := newTestApplication(t)
	registerAndConfirmOwner(t, app, defaultOwnerRegistration())
	for _, test := range []struct {
		query, field, code string
	}{
		{"end_date=2027-01-31", "start_date", "required"},
		{"start_date=2027-01-01", "end_date", "required"},
		{"start_date=2027-02-30&end_date=2027-03-01", "start_date", "invalid_date"},
		{"start_date=2027-02-01&end_date=2027-02-30", "end_date", "invalid_date"},
		{"start_date=&end_date=2027-01-31", "start_date", "invalid_date"},
		{"start_date=2027-01-01&end_date=", "end_date", "invalid_date"},
		{"start_date=&end_date=", "start_date", "invalid_date"},
		{"start_date=2027-01-01&end_date=2027-01-1", "end_date", "invalid_date"},
		{"start_date=2027-01-01&start_date=2027-01-02&end_date=2027-01-31", "start_date", "invalid_date"},
		{"start_date=2027-01-31&end_date=2027-01-01", "end_date", "invalid_period"},
		{"start_date=2025-01-01&end_date=2026-01-02", "end_date", "period_too_long"},
		{"start_date=2027-01-01&end_date=2027-01-31&limit=101", "limit", "invalid_limit"},
	} {
		t.Run(test.query, func(t *testing.T) {
			assertServiceRecordsFieldError(t, app.request(t, http.MethodGet, serviceRecordsPath+"?"+test.query, nil), test.field, test.code)
		})
	}
	if page := readServiceRecords(t, app, "start_date=2024-01-01&end_date=2024-12-31"); len(page.ServiceRecords) != 0 {
		t.Fatalf("unexpected records: %+v", page.ServiceRecords)
	}
}
