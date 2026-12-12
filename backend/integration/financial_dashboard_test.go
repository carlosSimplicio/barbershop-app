//go:build integration

package integration_test

import (
	"context"
	"net/http"
	"net/url"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	api "barbershop-app/backend/openapi/generated"

	"github.com/google/uuid"
)

const financialDashboardPath = "/api/v1/financial-dashboard"

func TestFinancialDashboardRequiresOwnerAndRemainsReadableAfterExpiration(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	professional := agendaProfessional(t, fixture.owner, "pro@"+fixture.pair.slug+".example.test")
	assertStatus(t, independentClient(t, fixture.owner).request(t, http.MethodGet, financialDashboardPath, nil), http.StatusUnauthorized)
	assertScheduleError(t, professional.request(t, http.MethodGet, financialDashboardPath, nil), http.StatusForbidden, "forbidden")

	expireAvailabilityTrialAt(t, fixture.pair, fixture.now)
	response := fixture.owner.request(t, http.MethodGet, financialDashboardPath, nil)
	assertStatus(t, response, http.StatusOK)
	assertAvailabilityNoStore(t, response)
	assertServiceRecordsFieldError(t, fixture.owner.request(t, http.MethodGet, financialDashboardPath+"?payment_method=pix&payment_method=cash", nil),
		"payment_method", "invalid_payment_method")
}

func readFinancialDashboard(t *testing.T, app *testApplication, query string) api.FinancialDashboardResponse {
	t.Helper()
	response := app.request(t, http.MethodGet, financialDashboardPath+"?"+query, nil)
	assertStatus(t, response, http.StatusOK)
	assertAvailabilityNoStore(t, response)
	var result api.FinancialDashboardResponse
	decodeJSON(t, response, &result)
	if result.ServiceRecords.Items == nil || result.Expenses != nil && result.Expenses.Items == nil {
		t.Fatalf("dashboard must return arrays for available pages: %+v", result)
	}
	return result
}

func TestFinancialDashboardMatchesCashBasisRowsAndCombinedFilters(t *testing.T) {
	fixture, completedAt := newCompletedFixture(t, commissionBody("percentage", "rate_basis_points", 1000))
	fixture.clock.Store(completedAt.Add(30 * time.Minute).Unix())
	readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, completionCorrectionPath(fixture.appointmentID),
		completionCorrectionInput("1", 801, "cash")))
	free := walkInBody(fixture.publicBookingFixture, fixture.now.Add(-24*time.Hour), map[string]any{"charged_amount_cents": 0})
	delete(free, "payment_method")
	decodeWalkIn(t, fixture.owner.request(t, http.MethodPost, walkInPath, free), http.StatusCreated)
	voided := decodeWalkIn(t, fixture.owner.request(t, http.MethodPost, walkInPath,
		walkInBody(fixture.publicBookingFixture, fixture.now, nil)), http.StatusCreated).WalkIn
	assertStatus(t, fixture.owner.request(t, http.MethodPost, walkInActionPath(voided.Id, "void"), completionVoidInput(voided.Version)), http.StatusOK)

	colleague := createServicesProfessional(t, fixture.owner, "Colega fictício", "colega-finance@example.test")
	otherService := createAgendaOptionsService(t, fixture.owner, "Serviço fictício")
	otherPair := fixture.pair
	otherPair.serviceID = otherService
	colleagueRecord, otherServiceRecord := uuid.New(), uuid.New()
	midnight := time.Date(2027, time.January, 1, 3, 0, 0, 0, time.UTC)
	seedWalkIn(t, fixture.pair, uuid.New(), fixture.pair.professionalID, midnight.Add(-time.Second))
	seedWalkIn(t, fixture.pair, uuid.New(), fixture.pair.professionalID, midnight)
	seedWalkIn(t, fixture.pair, colleagueRecord, colleague, fixture.now)
	seedWalkIn(t, otherPair, otherServiceRecord, fixture.pair.professionalID, fixture.now.Add(-time.Hour))
	runLookupSQL(t, "UPDATE service_records SET payment_method = 'cash' WHERE id IN ($1, $2)", colleagueRecord, otherServiceRecord)
	assertStatus(t, fixture.owner.request(t, http.MethodPost, "/api/v1/professionals/"+colleague+"/deactivation", nil), http.StatusOK)
	runLookupSQL(t, "UPDATE services SET active = false WHERE id = $1", otherService)

	addPaid := func(date string, amount int) expenseBody {
		return addExpense(t, fixture.owner, map[string]any{"status": "paid", "paid_date": date, "amount_cents": amount})
	}
	first := addPaid("2027-01-04", 5000)
	second := addPaid("2027-01-01", 6000)
	addExpense(t, fixture.owner, nil)
	addPaid("2026-12-31", 9000)
	canceled := addPaid("2027-01-04", 7000)
	changeExpense(t, fixture.owner, canceled.ID, "cancellation", reasonInput(canceled.Version, "Lançada por engano"))
	reversed := addPaid("2027-01-04", 8000)
	changeExpense(t, fixture.owner, reversed.ID, "payment-reversal", reasonInput(reversed.Version, "Não compensou"))

	general := readFinancialDashboard(t, fixture.owner, "limit=1&expense_limit=1")
	expected := api.ServiceRecordsSummary{CompletedCount: 5, RevenueCents: 3801, CommissionCents: 380, AverageTicketCents: 760}
	if general.Summary != expected || general.StartDate.Format(time.DateOnly) != "2027-01-01" ||
		general.EndDate.Format(time.DateOnly) != "2027-01-04" || general.TimeZone != saoPauloScheduleZone {
		t.Fatalf("unexpected overview: %+v", general)
	}
	if len(general.ServiceRecords.Items) != 1 || !general.ServiceRecords.HasMore ||
		!general.ServiceRecords.Items[0].RecognizedAt.Equal(completedAt) || general.ServiceRecords.Items[0].ChargedAmountCents != 801 {
		t.Fatalf("unexpected first service page: %+v", general.ServiceRecords)
	}
	if expenses := general.Expenses; expenses == nil || expenses.TotalCents != 11000 || expenses.NetIncomeCents != -7579 ||
		!expenses.HasMore || len(expenses.Items) != 1 || expenses.Items[0].Id.String() != first.ID {
		t.Fatalf("unexpected first expense page: %+v", expenses)
	}
	next := readFinancialDashboard(t, fixture.owner, "limit=1&offset=4&expense_limit=1&expense_offset=1")
	if next.Summary != general.Summary || len(next.ServiceRecords.Items) != 1 || next.ServiceRecords.HasMore ||
		!next.ServiceRecords.Items[0].RecognizedAt.Equal(midnight) || next.Expenses == nil || next.Expenses.HasMore ||
		next.Expenses.TotalCents != 11000 || len(next.Expenses.Items) != 1 || next.Expenses.Items[0].Id.String() != second.ID {
		t.Fatalf("pagination changed the report: %+v (expenses %+v)", next, next.Expenses)
	}
	filters := url.Values{"professional_id": {fixture.pair.professionalID}, "service_id": {fixture.pair.serviceID}, "payment_method": {"cash"}}
	filtered := readFinancialDashboard(t, fixture.owner, filters.Encode())
	if filtered.Summary != (api.ServiceRecordsSummary{CompletedCount: 1, RevenueCents: 801, CommissionCents: 80, AverageTicketCents: 801}) ||
		len(filtered.ServiceRecords.Items) != 1 || filtered.Expenses != nil {
		t.Fatalf("filters did not intersect: %+v", filtered)
	}
	for field, item := range map[string]struct{ filter, id string }{
		"professional_id": {colleague, colleagueRecord.String()}, "service_id": {otherService, otherServiceRecord.String()},
	} {
		inactive := readFinancialDashboard(t, fixture.owner, field+"="+item.filter)
		if len(inactive.ServiceRecords.Items) != 1 || inactive.ServiceRecords.Items[0].Id.String() != item.id || inactive.Expenses != nil {
			t.Fatalf("inactive %s lost its history: %+v", field, inactive)
		}
	}

	neighbor := newNeighborOwner(t, fixture.owner)
	empty := readFinancialDashboard(t, neighbor, "start_date=2027-01-01&end_date=2027-01-04")
	if empty.Summary != (api.ServiceRecordsSummary{}) || len(empty.ServiceRecords.Items) != 0 ||
		empty.Expenses == nil || empty.Expenses.TotalCents != 0 || len(empty.Expenses.Items) != 0 {
		t.Fatalf("data crossed establishments: %+v", empty)
	}
	for field, foreign := range map[string]string{"professional_id": fixture.pair.professionalID, "service_id": fixture.pair.serviceID} {
		foreignPage := readFinancialDashboard(t, neighbor, field+"="+foreign)
		unknownPage := readFinancialDashboard(t, neighbor, field+"="+uuid.NewString())
		if !reflect.DeepEqual(foreignPage, unknownPage) || len(foreignPage.ServiceRecords.Items) != 0 || foreignPage.Expenses != nil {
			t.Fatalf("foreign %s differed from an unknown filter: %+v", field, foreignPage)
		}
	}
}

func TestFinancialDashboardReadsRowsAndTotalsInOneSnapshot(t *testing.T) {
	now := time.Date(2027, time.January, 4, 12, 0, 0, 0, time.UTC)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	entered, updated := make(chan struct{}), make(chan struct{})
	var armed atomic.Bool
	app := newTestApplicationWithAvailabilityClock(t, func() time.Time {
		if armed.CompareAndSwap(true, false) {
			close(entered)
			select {
			case <-updated:
			case <-ctx.Done():
			}
		}
		return now
	})
	pair := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, true)
	recordID := uuid.New()
	seedWalkIn(t, pair, recordID, pair.professionalID, now)
	seedExpense(t, pair.establishmentID, expenseSeed{id: "31", planned: "2027-01-04", paid: "2027-01-04"})

	armed.Store(true)
	writer := make(chan error, 1)
	go func() {
		defer close(updated)
		select {
		case <-entered:
			_, err := integrationPool.Exec(ctx, "UPDATE service_records SET charged_amount_cents = 2000 WHERE id = $1", recordID)
			writer <- err
		case <-ctx.Done():
			writer <- ctx.Err()
		}
	}()
	before := readFinancialDashboard(t, app, "")
	if err := <-writer; err != nil {
		t.Fatal(err)
	}
	after := readFinancialDashboard(t, app, "")
	if before.Summary.RevenueCents != 1000 || len(before.ServiceRecords.Items) != 1 || before.ServiceRecords.Items[0].ChargedAmountCents != 1000 ||
		before.Expenses == nil || before.Expenses.NetIncomeCents != -100 ||
		after.Summary.RevenueCents != 2000 || len(after.ServiceRecords.Items) != 1 || after.ServiceRecords.Items[0].ChargedAmountCents != 2000 ||
		after.Expenses == nil || after.Expenses.NetIncomeCents != 900 {
		t.Fatalf("unexpected snapshots: before %+v (%+v), after %+v (%+v)", before, before.Expenses, after, after.Expenses)
	}
}
