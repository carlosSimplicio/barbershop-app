//go:build integration

package integration_test

import (
	"cmp"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	api "barbershop-app/backend/openapi/generated"

	"github.com/google/uuid"
)

// agendaEntry is one row of the order that the daily list builds from both arrays.
type agendaEntry struct {
	ID     uuid.UUID
	At     time.Time
	WalkIn bool
}

func seedWalkIn(t *testing.T, pair availabilityPair, id uuid.UUID, professionalID string, occurredAt time.Time) {
	t.Helper()
	runLookupSQL(t, `INSERT INTO service_records
		(id, establishment_id, professional_id, service_id, service_price_cents, charged_amount_cents, payment_method,
		 commission_rate_basis_points, commission_amount_cents, occurred_at, completed_at, completed_by, registered_at, walk_in_version)
		VALUES ($1, $2, $3, $4, 1000, 1000, 'pix', 1000, 100, $5, $5, $3, $5, 0)`,
		id, pair.establishmentID, professionalID, pair.serviceID, occurredAt)
}

func readAgendaEntries(t *testing.T, app *testApplication, query string) (api.OperationalAgendaResponse, []agendaEntry) {
	t.Helper()
	response := app.request(t, http.MethodGet, "/api/v1/appointments?"+query, nil)
	assertStatus(t, response, http.StatusOK)
	var page api.OperationalAgendaResponse
	decodeJSON(t, response, &page)
	if page.WalkIns == nil || page.Appointments == nil {
		t.Fatalf("agenda omitted an empty list: %+v", page)
	}
	entries := []agendaEntry{}
	for _, item := range page.Appointments {
		entries = append(entries, agendaEntry{item.Id, item.StartsAt, false})
	}
	for _, item := range page.WalkIns {
		entries = append(entries, agendaEntry{item.Id, item.OccurredAt, true})
	}
	slices.SortFunc(entries, func(left, right agendaEntry) int {
		return cmp.Or(left.At.Compare(right.At), cmp.Compare(left.ID.String(), right.ID.String()))
	})
	return page, entries
}

func TestAgendaPaginatesAppointmentsAndWalkInsTogether(t *testing.T) {
	now := time.Date(2027, time.February, 2, 1, 0, 0, 0, time.UTC)
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return now })
	pair := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, true)
	client := seedLookupClient(t, pair, lookupPhone)
	midnight := time.Date(2027, time.February, 1, 3, 0, 0, 0, time.UTC)
	id := func(position int) uuid.UUID {
		return uuid.MustParse("00000000-0000-4000-8000-00000000000" + strconv.Itoa(position))
	}
	seedWalkIn(t, pair, uuid.New(), pair.professionalID, midnight.Add(-time.Second))
	seedWalkIn(t, pair, uuid.New(), pair.professionalID, midnight.AddDate(0, 0, 1))
	expected := []agendaEntry{
		{id(1), midnight, true},
		{id(2), midnight, false},
		{id(3), midnight, true},
		{id(5), midnight.Add(time.Hour), true},
		{id(4), midnight.Add(2 * time.Hour), true},
		{id(6), midnight.Add(3 * time.Hour), false},
		{id(7), midnight.AddDate(0, 0, 1).Add(-time.Second), true},
	}
	for _, entry := range expected {
		if entry.WalkIn {
			seedWalkIn(t, pair, entry.ID, pair.professionalID, entry.At)
		} else {
			seedLookupAppointment(t, pair, client, entry.ID, entry.At, "scheduled")
		}
	}

	var collected []agendaEntry
	for offset := 0; offset < len(expected); offset += 2 {
		page, entries := readAgendaEntries(t, app, "date=2027-02-01&limit=2&offset="+strconv.Itoa(offset))
		if page.HasMore != (offset+2 < len(expected)) || len(entries) > 2 {
			t.Fatalf("offset %d: has_more=%v entries=%+v", offset, page.HasMore, entries)
		}
		collected = append(collected, entries...)
	}
	if !reflect.DeepEqual(collected, expected) {
		t.Fatalf("unexpected order:\n got %+v\nwant %+v", collected, expected)
	}
	located, entries := readAgendaEntries(t, app, "date=2027-02-01&limit=2&appointment_id="+id(6).String())
	if located.Offset != 4 || !reflect.DeepEqual(entries, expected[4:6]) {
		t.Fatalf("walk-ins before the appointment were ignored: offset=%d entries=%+v", located.Offset, entries)
	}
	if page, _ := readAgendaEntries(t, app, "date=2027-02-01&limit=2&appointment_id="+id(7).String()); page.Offset != 0 {
		t.Fatalf("a walk-in was located as an appointment: %+v", page)
	}
}

func TestAgendaWalkInsFollowScopeAndStayReadable(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	professional := agendaProfessional(t, fixture.owner, "pro@"+fixture.pair.slug+".example.test")
	other := createServicesProfessional(t, fixture.owner, "Outra profissional", "outra-lista@example.test")
	identified := decodeWalkIn(t, fixture.owner.request(t, http.MethodPost, walkInPath, walkInBody(fixture, fixture.now, map[string]any{
		"client": map[string]any{"name": "Cliente fictício", "phone": "(11) 0000-0000"}, "charged_amount_cents": 700,
	})), http.StatusCreated).WalkIn
	otherID := uuid.New()
	seedWalkIn(t, fixture.pair, otherID, other, fixture.now.Add(-time.Hour))
	runLookupSQL(t, `UPDATE service_records SET voided_at = occurred_at, voided_by = completed_by, void_reason = 'Motivo', walk_in_version = 1 WHERE id = $1`, otherID)

	foreign := independentClient(t, fixture.owner)
	registration := defaultOwnerRegistration()
	registration.Slug, registration.Email = "agenda-avulsa", "agenda-avulsa@example.test"
	registerAndConfirmOwner(t, foreign, registration)

	expireAvailabilityTrialAt(t, fixture.pair, fixture.now)
	ownerPage, _ := readAgendaEntries(t, fixture.owner, "date=2027-01-04")
	if len(ownerPage.WalkIns) != 2 || ownerPage.CanWrite {
		t.Fatalf("unexpected owner page: %+v", ownerPage)
	}
	voided := ownerPage.WalkIns[0]
	if voided.Id != otherID || voided.ClientName != nil || voided.Version != "1" || voided.Completion.VoidedAt == nil || voided.Completion.ChargedAmountCents != 1000 {
		t.Fatalf("unexpected voided walk-in: %+v", voided)
	}
	// The daily list returns the same record that the registration confirmed.
	if !reflect.DeepEqual(ownerPage.WalkIns[1], identified) {
		t.Fatalf("list and confirmation differ: %+v / %+v", ownerPage.WalkIns[1], identified)
	}
	for name, page := range map[string]func() (api.OperationalAgendaResponse, []agendaEntry){
		"professional": func() (api.OperationalAgendaResponse, []agendaEntry) {
			return readAgendaEntries(t, professional, "date=2027-01-04")
		},
		"owner filter": func() (api.OperationalAgendaResponse, []agendaEntry) {
			return readAgendaEntries(t, fixture.owner, "date=2027-01-04&professional_id="+fixture.pair.professionalID)
		},
	} {
		if result, _ := page(); len(result.WalkIns) != 1 || result.WalkIns[0].Id != identified.Id {
			t.Fatalf("%s returned %+v", name, result.WalkIns)
		}
	}
	if page, _ := readAgendaEntries(t, foreign, "date=2027-01-04"); len(page.WalkIns) != 0 {
		t.Fatalf("walk-ins crossed establishments: %+v", page.WalkIns)
	}
}

func TestAgendaPlacesWalkInsOfRepeatedMidnightInTheSameDay(t *testing.T) {
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return time.Date(2027, time.January, 4, 12, 0, 0, 0, time.UTC) })
	pair := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, true)
	// Clocks in São Paulo went back from 00:00 to 23:00 when daylight saving time ended on 2018-02-18.
	firstOccurrence := time.Date(2018, time.February, 18, 1, 30, 0, 0, time.UTC)
	for _, occurredAt := range []time.Time{firstOccurrence, firstOccurrence.Add(time.Hour)} {
		seedWalkIn(t, pair, uuid.New(), pair.professionalID, occurredAt)
	}
	seedWalkIn(t, pair, uuid.New(), pair.professionalID, firstOccurrence.Add(90*time.Minute))
	if page, _ := readAgendaEntries(t, app, "date=2018-02-17"); len(page.WalkIns) != 2 {
		t.Fatalf("unexpected repeated hour: %+v", page.WalkIns)
	}
}
