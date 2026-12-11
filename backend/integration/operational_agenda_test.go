//go:build integration

package integration_test

import (
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
)

type operationalAgendaPage struct {
	Date         string    `json:"date"`
	TimeZone     string    `json:"time_zone"`
	AsOf         time.Time `json:"as_of"`
	Offset       int       `json:"offset"`
	CanWrite     bool      `json:"can_write"`
	HasMore      bool      `json:"has_more"`
	Appointments []struct {
		ID               uuid.UUID `json:"id"`
		ProfessionalID   uuid.UUID `json:"professional_id"`
		ClientName       string    `json:"client_name"`
		ProfessionalName string    `json:"professional_name"`
		ServiceName      string    `json:"service_name"`
		StartsAt         time.Time `json:"starts_at"`
		EndsAt           time.Time `json:"ends_at"`
		State            string    `json:"state"`
		Version          string    `json:"version"`
	} `json:"appointments"`
}

func TestOperationalAgendaListsLocalDayWithStablePaginationAndTenantIsolation(t *testing.T) {
	now := time.Date(2027, time.February, 2, 2, 30, 0, 0, time.UTC)
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time { return now })
	owner := defaultOwnerRegistration()
	pair := createAvailabilityPair(t, app, owner, 30, false)
	client := seedLookupClient(t, pair, lookupPhone)
	firstStart := time.Date(2027, time.February, 1, 3, 0, 0, 0, time.UTC)
	seedLookupAppointment(t, pair, client, uuid.New(), firstStart.Add(-time.Minute), "no_show")
	seedLookupAppointment(t, pair, client, uuid.New(), firstStart.AddDate(0, 0, 1), "scheduled")
	states := []string{"scheduled", "completed", "canceled", "no_show"}
	ids := []uuid.UUID{
		uuid.MustParse("00000000-0000-4000-8000-000000000001"),
		uuid.MustParse("00000000-0000-4000-8000-000000000002"),
		uuid.MustParse("00000000-0000-4000-8000-000000000003"),
		uuid.MustParse("00000000-0000-4000-8000-000000000004"),
	}
	for index, state := range states {
		seedLookupAppointment(t, pair, client, ids[index], firstStart, state)
	}
	runLookupSQL(t, "UPDATE users SET active = false WHERE id = $1", pair.professionalID)
	other := independentClient(t, app)
	owner.Slug, owner.Email, owner.TimeZone = "agenda-manaus", "agenda-manaus@example.test", "America/Manaus"
	otherPair := createAvailabilityPair(t, other, owner, 30, false)
	otherClient := seedLookupClient(t, otherPair, lookupPhone)
	otherID := uuid.New()
	seedLookupAppointment(t, otherPair, otherClient, otherID, firstStart.Add(time.Hour), "scheduled")
	path := "/api/v1/appointments"
	response := app.request(t, http.MethodGet, path+"?limit=2", nil)
	assertAvailabilityNoStore(t, response)
	first := readOperationalAgendaPage(t, response)
	if first.Date != "2027-02-01" || first.TimeZone != "America/Sao_Paulo" || !first.AsOf.Equal(now) || first.Offset != 0 || !first.CanWrite || !first.HasMore || len(first.Appointments) != 2 {
		t.Fatalf("unexpected first agenda page: %+v", first)
	}
	item := first.Appointments[0]
	if item.ID != ids[0] || item.ProfessionalID.String() != pair.professionalID || item.ClientName != "Cliente fictício" || item.ServiceName != "Serviço" || item.ProfessionalName != "Profissional" || !item.StartsAt.Equal(firstStart) || !item.EndsAt.Equal(firstStart.Add(30*time.Minute)) || item.State != states[0] || item.Version != "0" {
		t.Fatalf("unexpected agenda record: %+v", item)
	}
	second := readOperationalAgendaPage(t, app.request(t, http.MethodGet, path+"?date=2027-02-01&limit=2&offset=2", nil))
	gotIDs, gotStates := []uuid.UUID{}, []string{}
	for _, page := range []operationalAgendaPage{first, second} {
		for _, appointment := range page.Appointments {
			gotIDs, gotStates = append(gotIDs, appointment.ID), append(gotStates, appointment.State)
		}
	}
	if second.HasMore || !reflect.DeepEqual(gotIDs, ids) || !reflect.DeepEqual(gotStates, states) {
		t.Fatalf("agenda pagination returned ids=%v, states=%v, has_more=%v", gotIDs, gotStates, second.HasMore)
	}
	located := readOperationalAgendaPage(t, app.request(t, http.MethodGet, path+"?date=2027-02-01&limit=2&professional_id="+pair.professionalID+"&appointment_id="+ids[3].String(), nil))
	if located.Offset != 2 || !reflect.DeepEqual(located, second) {
		t.Fatalf("locating a tied start should return its page: %+v", located)
	}
	foreignLocation := readOperationalAgendaPage(t, app.request(t, http.MethodGet, path+"?limit=2&appointment_id="+otherID.String(), nil))
	if !reflect.DeepEqual(foreignLocation, first) {
		t.Fatalf("foreign appointment should leave the first page selected: %+v", foreignLocation)
	}
	foreign := readOperationalAgendaPage(t, other.request(t, http.MethodGet, path+"?date=2027-02-01", nil))
	if foreign.TimeZone != "America/Manaus" || len(foreign.Appointments) != 1 || foreign.Appointments[0].ID != otherID {
		t.Fatalf("unexpected agenda for other establishment: %+v", foreign)
	}
	filtered := readOperationalAgendaPage(t, app.request(t, http.MethodGet, path+"?professional_id="+pair.professionalID, nil))
	if len(filtered.Appointments) != len(ids) {
		t.Fatalf("owner filter omitted records of an inactive professional: %+v", filtered)
	}
	foreignFilter := readOperationalAgendaPage(t, app.request(t, http.MethodGet, path+"?professional_id="+otherPair.professionalID, nil))
	if foreignFilter.Appointments == nil || len(foreignFilter.Appointments) != 0 {
		t.Fatalf("owner filter crossed establishments: %+v", foreignFilter)
	}
	firstCivilDate := readOperationalAgendaPage(t, app.request(t, http.MethodGet, path+"?date=0001-01-01", nil))
	if firstCivilDate.Date != "0001-01-01" || len(firstCivilDate.Appointments) != 0 {
		t.Fatalf("explicit civil date was treated as absent: %+v", firstCivilDate)
	}
	for _, query := range []string{"date=2027-02-30", "limit=0", "limit=101", "offset=-1", "offset=2147483648", "offset=0&appointment_id=" + ids[3].String()} {
		assertStatus(t, app.request(t, http.MethodGet, path+"?"+query, nil), http.StatusBadRequest)
	}
}

func TestOperationalAgendaRestrictsProfessionalAndKeepsReadingAfterExpiration(t *testing.T) {
	app := newTestApplication(t)
	pair := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, false)
	secondProfessional := pair
	secondProfessional.professionalID = createServicesProfessional(t, app, "Segunda profissional", "outra@example.test")
	client := seedLookupClient(t, pair, lookupPhone)
	start := time.Date(2027, time.February, 1, 12, 0, 0, 0, time.UTC)
	ownID := uuid.New()
	seedLookupAppointment(t, pair, client, ownID, start, "scheduled")
	otherID := uuid.New()
	seedLookupAppointment(t, secondProfessional, client, otherID, start, "scheduled")
	path := "/api/v1/appointments?date=2027-02-01"
	professional := independentClient(t, app)
	assertScheduleError(t, professional.request(t, http.MethodGet, path, nil), http.StatusUnauthorized, "authentication_required")
	credentials := map[string]string{"email": "pro@" + pair.slug + ".example.test", "password": "senha-temporaria"}
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/login", credentials), http.StatusOK)
	assertScheduleError(t, professional.request(t, http.MethodGet, path, nil), http.StatusForbidden, "password_change_required")
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/password/change", map[string]string{"new_password": "senha-definitiva"}), http.StatusNoContent)
	assertScheduleError(t, professional.request(t, http.MethodGet, path+"&professional_id="+secondProfessional.professionalID, nil), http.StatusForbidden, "forbidden")
	page := readOperationalAgendaPage(t, professional.request(t, http.MethodGet, path, nil))
	if !page.CanWrite || len(page.Appointments) != 1 || page.Appointments[0].ID != ownID {
		t.Fatalf("professional agenda = %+v", page)
	}
	expireAvailabilityTrialAt(t, pair, time.Now().Add(-time.Minute))
	page = readOperationalAgendaPage(t, professional.request(t, http.MethodGet, path, nil))
	if page.CanWrite || len(page.Appointments) != 1 || page.Appointments[0].ID != ownID {
		t.Fatalf("agenda after expiration = %+v", page)
	}
	page = readOperationalAgendaPage(t, professional.request(t, http.MethodGet, path+"&limit=1&appointment_id="+otherID.String(), nil))
	if page.CanWrite || page.Offset != 0 || len(page.Appointments) != 1 || page.Appointments[0].ID != ownID {
		t.Fatalf("locating another professional's appointment should preserve the caller's first page: %+v", page)
	}
	ownerPage := readOperationalAgendaPage(t, app.request(t, http.MethodGet, path, nil))
	if ownerPage.CanWrite || len(ownerPage.Appointments) != 2 {
		t.Fatalf("owner agenda after expiration = %+v", ownerPage)
	}
}

func TestOperationalAgendaPlacesBothOccurrencesOfRepeatedMidnightInTheSameDay(t *testing.T) {
	app := newTestApplication(t)
	owner := defaultOwnerRegistration()
	owner.TimeZone = "Atlantic/Azores"
	pair := createAvailabilityPair(t, app, owner, 30, false)
	client := seedLookupClient(t, pair, lookupPhone)
	neighbor, first, second := uuid.New(), uuid.New(), uuid.New()
	firstOccurrence := time.Date(2027, time.October, 31, 0, 15, 0, 0, time.UTC)
	seedLookupAppointment(t, pair, client, neighbor, firstOccurrence.Add(-30*time.Minute), "canceled")
	seedLookupAppointment(t, pair, client, first, firstOccurrence, "scheduled")
	seedLookupAppointment(t, pair, client, second, firstOccurrence.Add(time.Hour), "scheduled")
	previousDay := readOperationalAgendaPage(t, app.request(t, http.MethodGet, "/api/v1/appointments?date=2027-10-30", nil))
	if len(previousDay.Appointments) != 1 || previousDay.Appointments[0].ID != neighbor {
		t.Fatalf("agenda for 30 October = %+v", previousDay)
	}
	transitionDay := readOperationalAgendaPage(t, app.request(t, http.MethodGet, "/api/v1/appointments?date=2027-10-31", nil))
	if len(transitionDay.Appointments) != 2 || transitionDay.Appointments[0].ID != first || transitionDay.Appointments[1].ID != second {
		t.Fatalf("agenda for 31 October = %+v", transitionDay)
	}
	located := readOperationalAgendaPage(t, app.request(t, http.MethodGet, "/api/v1/appointments?date=2027-10-31&limit=1&appointment_id="+second.String(), nil))
	if located.Offset != 1 || located.HasMore || len(located.Appointments) != 1 || located.Appointments[0].ID != second {
		t.Fatalf("locating an appointment in the repeated hour returned the wrong page: %+v", located)
	}
	outsideDay := readOperationalAgendaPage(t, app.request(t, http.MethodGet, "/api/v1/appointments?date=2027-10-31&limit=1&appointment_id="+neighbor.String(), nil))
	if outsideDay.Offset != 0 || !outsideDay.HasMore || len(outsideDay.Appointments) != 1 || outsideDay.Appointments[0].ID != first {
		t.Fatalf("locating an appointment outside the requested day changed the listing: %+v", outsideDay)
	}
}

func readOperationalAgendaPage(t *testing.T, response *http.Response) operationalAgendaPage {
	t.Helper()
	assertStatus(t, response, http.StatusOK)
	var page operationalAgendaPage
	decodeJSON(t, response, &page)
	return page
}
