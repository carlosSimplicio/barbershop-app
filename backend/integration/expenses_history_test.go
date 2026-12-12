//go:build integration

package integration_test

import (
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
)

type expenseHistoryValues struct {
	Description string              `json:"description"`
	Category    expenseCategoryBody `json:"category"`
	AmountCents int                 `json:"amount_cents"`
	PlannedDate string              `json:"planned_date"`
	PaidDate    string              `json:"paid_date"`
	Status      string              `json:"status"`
}

type expenseHistoryBody struct {
	ExpenseID string `json:"expense_id"`
	TimeZone  string `json:"time_zone"`
	Limit     int    `json:"limit"`
	Offset    int    `json:"offset"`
	HasMore   bool   `json:"has_more"`
	Items     []struct {
		ID        string    `json:"id"`
		Kind      string    `json:"kind"`
		ChangedAt time.Time `json:"changed_at"`
		Actor     struct {
			Source string `json:"source"`
			Role   string `json:"role"`
		} `json:"actor"`
		Reason string                `json:"reason"`
		Before *expenseHistoryValues `json:"before"`
		After  expenseHistoryValues  `json:"after"`
	} `json:"items"`
}

func (page expenseHistoryBody) kinds() []string {
	kinds := []string{}
	for _, item := range page.Items {
		kinds = append(kinds, item.Kind)
	}
	return kinds
}

func readExpenseHistory(t *testing.T, app *testApplication, id, query string) expenseHistoryBody {
	t.Helper()
	response := app.request(t, http.MethodGet, expenseActionPath(id, "history")+query, nil)
	assertStatus(t, response, http.StatusOK)
	assertAvailabilityNoStore(t, response)
	var page expenseHistoryBody
	decodeJSON(t, response, &page)
	if page.ExpenseID != id || page.TimeZone != saoPauloScheduleZone {
		t.Fatalf("unexpected page: %+v", page)
	}
	return page
}

func TestExpenseHistoryShowsEveryChange(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	category := addExpenseCategory(t, fixture.owner, "Uniformes")
	expense := addExpense(t, fixture.owner, nil)
	addExpense(t, fixture.owner, map[string]any{"description": "Outra conta"})
	expense = editExpense(t, fixture.owner, expense, map[string]any{"amount_cents": 9900, "category_id": category.ID})
	expense = changeExpense(t, fixture.owner, expense.ID, "payment", paymentInput(expense.Version, "2027-01-04"))
	expense = changeExpense(t, fixture.owner, expense.ID, "payment-reversal", reasonInput(expense.Version, "Não compensou"))
	// The order follows the versions even when the clock moves backward.
	fixture.clock.Add(-int64(time.Hour.Seconds()))
	changeExpense(t, fixture.owner, expense.ID, "cancellation", reasonInput(expense.Version, "Engano"))
	assertStatus(t, fixture.owner.request(t, http.MethodPatch, expenseCategoriesPath+"/"+category.ID, map[string]any{"name": "Fardamento", "active": false}), http.StatusOK)

	page := readExpenseHistory(t, fixture.owner, expense.ID, "")
	if want := []string{"canceled", "payment_reverted", "paid", "edited", "created"}; !reflect.DeepEqual(page.kinds(), want) || page.HasMore || page.Limit != 20 || page.Offset != 0 {
		t.Fatalf("history = %v, want %v (%+v)", page.kinds(), want, page)
	}
	custom := expenseCategoryBody{ID: category.ID, Kind: "custom", Name: "Fardamento", Active: false}
	created := expenseHistoryValues{Description: "Aluguel fictício", Category: expenseCategoryBody{ID: "rent", Kind: "default", Name: "Aluguel", Active: true},
		AmountCents: 150000, PlannedDate: "2027-01-04", Status: "planned"}
	edited := created
	edited.Category, edited.AmountCents = custom, 9900
	paid := edited
	paid.Status, paid.PaidDate = "paid", "2027-01-04"
	canceled := edited
	canceled.Status = "canceled"
	for index, expected := range []struct {
		before *expenseHistoryValues
		after  expenseHistoryValues
		reason string
		at     time.Time
	}{
		{&edited, canceled, "Engano", fixture.now.Add(-time.Hour)},
		{&paid, edited, "Não compensou", fixture.now},
		{&edited, paid, "", fixture.now},
		{&created, edited, "", fixture.now},
		{nil, created, "", fixture.now},
	} {
		item := page.Items[index]
		if !reflect.DeepEqual(item.Before, expected.before) || item.After != expected.after || item.Reason != expected.reason || !item.ChangedAt.Equal(expected.at) ||
			item.Actor.Source != "staff" || item.Actor.Role != "owner" || uuid.Validate(item.ID) != nil {
			t.Errorf("unexpected %s entry: %+v (before %+v)", item.Kind, item, item.Before)
		}
	}

	first, last := readExpenseHistory(t, fixture.owner, expense.ID, "?limit=2"), readExpenseHistory(t, fixture.owner, expense.ID, "?limit=2&offset=4")
	if !first.HasMore || !reflect.DeepEqual(first.kinds(), []string{"canceled", "payment_reverted"}) || last.HasMore || !reflect.DeepEqual(last.kinds(), []string{"created"}) {
		t.Fatalf("unexpected pages: %+v and %+v", first, last)
	}
	if beyond := readExpenseHistory(t, fixture.owner, expense.ID, "?offset=5"); beyond.HasMore || len(beyond.Items) != 0 {
		t.Fatalf("unexpected page past the end: %+v", beyond)
	}
	expireAvailabilityTrialAt(t, fixture.pair, time.Now().Add(-time.Hour))
	if page := readExpenseHistory(t, fixture.owner, expense.ID, ""); len(page.Items) != 5 {
		t.Fatalf("unexpected read-only history: %+v", page)
	}
}

func TestExpenseHistoryEnforcesScopeAndInput(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	expense := addExpense(t, fixture.owner, nil)
	path := expenseActionPath(expense.ID, "history")
	professional := agendaProfessional(t, fixture.owner, "pro@"+fixture.pair.slug+".example.test")
	assertScheduleError(t, professional.request(t, http.MethodGet, path, nil), http.StatusForbidden, "forbidden")
	assertScheduleError(t, newNeighborOwner(t, fixture.owner).request(t, http.MethodGet, path, nil), http.StatusNotFound, "not_found")
	assertScheduleError(t, fixture.owner.request(t, http.MethodGet, expenseActionPath(uuid.NewString(), "history"), nil), http.StatusNotFound, "not_found")
	assertExpenseFieldError(t, fixture.owner.request(t, http.MethodGet, path+"?limit=0", nil), http.StatusBadRequest, "validation_failed", "limit", "invalid_limit")
	assertExpenseFieldError(t, fixture.owner.request(t, http.MethodGet, path+"?offset=-1", nil), http.StatusBadRequest, "validation_failed", "offset", "invalid_offset")
}
