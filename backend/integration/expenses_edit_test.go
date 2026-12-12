//go:build integration

package integration_test

import (
	"context"
	"maps"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
)

func editInput(version string, fields map[string]any) map[string]any {
	body := map[string]any{"version": version}
	maps.Copy(body, fields)
	return body
}

func sendExpenseEdit(t *testing.T, app *testApplication, id, version string, fields map[string]any) *http.Response {
	t.Helper()
	return app.request(t, http.MethodPatch, expensesPath+"/"+id, editInput(version, fields))
}

func editExpense(t *testing.T, app *testApplication, current expenseBody, fields map[string]any) expenseBody {
	t.Helper()
	return decodeExpense(t, sendExpenseEdit(t, app, current.ID, current.Version, fields), http.StatusOK)
}

func TestOwnerEditsPlannedOverdueAndPaidExpenses(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	category := addExpenseCategory(t, fixture.owner, "Uniformes")
	created := addExpense(t, fixture.owner, nil)

	edited := editExpense(t, fixture.owner, created, map[string]any{
		"description": "  Uniformes fictícios ", "category_id": category.ID, "amount_cents": 9900, "planned_date": "2027-01-06",
	})
	if edited.Description != "Uniformes fictícios" || edited.Category.ID != category.ID || edited.AmountCents != 9900 || edited.PlannedDate != "2027-01-06" ||
		edited.Status != "planned" || edited.Version != "1" {
		t.Fatalf("unexpected edited expense: %+v", edited)
	}
	var recorded string
	if err := integrationPool.QueryRow(t.Context(), `SELECT concat_ws('|', previous_description, previous_default_category_code, previous_amount_cents, previous_planned_date,
			new_description, new_category_id = $2, new_amount_cents, new_planned_date, changed_by = (SELECT created_by FROM expenses WHERE id = $1), changed_at = $3)
		FROM expense_changes WHERE expense_id = $1 AND kind = 'edited' AND reason IS NULL`, created.ID, category.ID, fixture.now).Scan(&recorded); err != nil ||
		recorded != "Aluguel fictício|rent|150000|2027-01-04|Uniformes fictícios|t|9900|2027-01-06|t|t" {
		t.Fatalf("recorded edit = %q, error = %v", recorded, err)
	}

	// An overdue expense in a deactivated category keeps both while other fields change.
	assertStatus(t, fixture.owner.request(t, http.MethodPatch, expenseCategoriesPath+"/"+category.ID, map[string]any{"active": false}), http.StatusOK)
	fixture.clock.Add(int64((72 * time.Hour).Seconds()))
	overdue := editExpense(t, fixture.owner, edited, map[string]any{"amount_cents": 8800, "planned_date": "2027-01-06", "category_id": category.ID})
	if !overdue.Overdue || overdue.AmountCents != 8800 || overdue.Category.ID != category.ID || overdue.Category.Active {
		t.Fatalf("unexpected overdue expense: %+v", overdue)
	}

	paid := changeExpense(t, fixture.owner, created.ID, "payment", paymentInput(overdue.Version, "2027-01-07"))
	corrected := editExpense(t, fixture.owner, paid, map[string]any{"paid_date": "2027-01-05", "planned_date": "2026-12-01"})
	if corrected.Status != "paid" || corrected.PaidDate != "2027-01-05" || corrected.PlannedDate != "2026-12-01" || corrected.Overdue || corrected.AmountCents != 8800 {
		t.Fatalf("unexpected corrected payment: %+v", corrected)
	}
	assertLastExpenseChange(t, created.ID, "edited|-|3|4|paid|2027-01-07|paid|2027-01-05")
	assertExpenseCounts(t, fixture.pair.establishmentID, 1, 5, true)
}

func TestExpenseEditWithoutChangesKeepsTheVersion(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	created := addExpense(t, fixture.owner, nil)
	same := map[string]any{"description": " " + created.Description, "category_id": "rent", "amount_cents": created.AmountCents, "planned_date": created.PlannedDate}
	if unchanged := editExpense(t, fixture.owner, created, same); unchanged != created {
		t.Fatalf("unchanged = %+v, want %+v", unchanged, created)
	}
	assertExpenseCounts(t, fixture.pair.establishmentID, 1, 1, true)

	change := map[string]any{"amount_cents": 100}
	edited := editExpense(t, fixture.owner, created, change)
	if replay := editExpense(t, fixture.owner, created, change); replay != edited {
		t.Fatalf("replay = %+v, want %+v", replay, edited)
	}
	// The same values in the current expense do not make these different requests replays.
	assertExpenseConflict(t, sendExpenseEdit(t, fixture.owner, created.ID, created.Version, map[string]any{"description": created.Description}))
	assertExpenseConflict(t, sendExpenseEdit(t, fixture.owner, created.ID, created.Version, map[string]any{"amount_cents": 100, "description": created.Description}))
	assertExpenseConflict(t, sendExpenseEdit(t, fixture.owner, created.ID, created.Version, map[string]any{"amount_cents": 200}))
	editExpense(t, fixture.owner, edited, map[string]any{"amount_cents": 300})
	assertExpenseConflict(t, sendExpenseEdit(t, fixture.owner, created.ID, created.Version, change))
	assertExpenseCounts(t, fixture.pair.establishmentID, 1, 3, true)
}

func TestExpenseEditsWithoutRequestDigestRemainReadableAndEditable(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	created := addExpense(t, fixture.owner, nil)
	change := map[string]any{"description": "  Uniformes "}
	edited := editExpense(t, fixture.owner, created, change)
	if replay := editExpense(t, fixture.owner, created, map[string]any{"description": "Uniformes"}); replay != edited {
		t.Fatalf("replay with normalized values = %+v, want %+v", replay, edited)
	}

	// During deployment the previous backend can still write history without a digest.
	if _, err := integrationPool.Exec(t.Context(), "UPDATE expense_changes SET edit_request_digest = NULL WHERE expense_id = $1 AND kind = 'edited'", created.ID); err != nil {
		t.Fatal(err)
	}
	assertExpenseConflict(t, sendExpenseEdit(t, fixture.owner, created.ID, created.Version, change))
	if history := readExpenseHistory(t, fixture.owner, created.ID, ""); len(history.Items) != 2 {
		t.Fatalf("history has %d items, want 2", len(history.Items))
	}
	editExpense(t, fixture.owner, edited, map[string]any{"description": "Manutenção"})
	assertExpenseCounts(t, fixture.pair.establishmentID, 1, 3, true)
}

func TestExpenseEditRefusesInvalidRequests(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	inactive := addExpenseCategory(t, fixture.owner, "Antiga")
	assertStatus(t, fixture.owner.request(t, http.MethodPatch, expenseCategoriesPath+"/"+inactive.ID, map[string]any{"active": false}), http.StatusOK)
	foreign := addExpenseCategory(t, newNeighborOwner(t, fixture.owner), "Vizinha")
	planned := addExpense(t, fixture.owner, nil)
	paid := addExpense(t, fixture.owner, map[string]any{"status": "paid", "paid_date": "2027-01-04"})
	for _, test := range []struct {
		expense     expenseBody
		field, code string
		value       any
	}{
		{planned, "version", "invalid_version", nil},
		{planned, "description", "invalid_description", " "},
		{planned, "description", "invalid_description", nil},
		{planned, "amount_cents", "invalid_amount", 0},
		{planned, "amount_cents", "invalid_amount", 1_000_000_000},
		{planned, "amount_cents", "invalid_amount", nil},
		{planned, "category_id", "category_unavailable", inactive.ID},
		{planned, "category_id", "category_unavailable", foreign.ID},
		{planned, "category_id", "category_unavailable", "unknown"},
		{planned, "category_id", "category_unavailable", nil},
		{planned, "planned_date", "past_planned_date", "2027-01-03"},
		{planned, "planned_date", "invalid_date", nil},
		{planned, "paid_date", "unexpected_paid_date", "2027-01-04"},
		{paid, "paid_date", "future_paid_date", "2027-01-05"},
		{paid, "paid_date", "early_paid_date", "0026-12-12"},
		{paid, "planned_date", "early_planned_date", "0026-12-12"},
		{paid, "paid_date", "invalid_date", nil},
	} {
		assertExpenseFieldError(t, sendExpenseEdit(t, fixture.owner, test.expense.ID, "0", map[string]any{test.field: test.value}),
			http.StatusBadRequest, "validation_failed", test.field, test.code)
	}
	for _, fields := range []map[string]any{{}, {"status": "paid"}, {"amount_cents": 100, "reason": "Ajuste"}} {
		assertScheduleError(t, sendExpenseEdit(t, fixture.owner, planned.ID, "0", fields), http.StatusBadRequest, "invalid_request")
	}
	assertExpenseCounts(t, fixture.pair.establishmentID, 2, 2, true)
}

func TestExpenseCancellationIsFinalAndKeepsTheValues(t *testing.T) {
	for _, status := range []string{"planned", "paid"} {
		t.Run(status, func(t *testing.T) {
			fixture := newPublicBookingFixture(t)
			changes, paidDate, recordedDate := map[string]any{"status": status}, "", "-"
			if status == "paid" {
				paidDate, recordedDate = "2027-01-02", "2027-01-02"
				changes["paid_date"] = paidDate
			}
			created := addExpense(t, fixture.owner, changes)
			assertExpenseFieldError(t, fixture.owner.request(t, http.MethodPost, expenseActionPath(created.ID, "cancellation"), reasonInput("0", " ")),
				http.StatusBadRequest, "validation_failed", "reason", "invalid_reason")

			input := reasonInput("0", " Lançada por engano ")
			canceled := changeExpense(t, fixture.owner, created.ID, "cancellation", input)
			if canceled.Status != "canceled" || canceled.CancellationReason != "Lançada por engano" || canceled.CanceledAt == nil || !canceled.CanceledAt.Equal(fixture.now) ||
				canceled.PaidDate != paidDate || canceled.AmountCents != created.AmountCents || canceled.PlannedDate != created.PlannedDate || canceled.Overdue {
				t.Fatalf("unexpected canceled expense: %+v", canceled)
			}
			assertLastExpenseChange(t, created.ID, "canceled|Lançada por engano|0|1|"+status+"|"+recordedDate+"|canceled|"+recordedDate)
			if replay := changeExpense(t, fixture.owner, created.ID, "cancellation", input); replay.Version != canceled.Version {
				t.Fatalf("unexpected replay: %+v", replay)
			}

			assertExpenseConflict(t, fixture.owner.request(t, http.MethodPost, expenseActionPath(created.ID, "cancellation"), reasonInput("1", "De novo")))
			assertExpenseConflict(t, fixture.owner.request(t, http.MethodPost, expenseActionPath(created.ID, "payment"), paymentInput("1", "2027-01-04")))
			assertExpenseConflict(t, fixture.owner.request(t, http.MethodPost, expenseActionPath(created.ID, "payment-reversal"), reasonInput("1", "Engano")))
			for _, fields := range []map[string]any{{"amount_cents": 100}, {"amount_cents": created.AmountCents}, {"paid_date": "2027-01-04"}} {
				assertExpenseConflict(t, sendExpenseEdit(t, fixture.owner, created.ID, "1", fields))
			}
			assertExpenseCounts(t, fixture.pair.establishmentID, 1, 2, true)
		})
	}
}

func TestExpenseEditAndCancellationEnforceScopeAndAccess(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	created := addExpense(t, fixture.owner, nil)
	neighbor := newNeighborOwner(t, fixture.owner)
	professional := agendaProfessional(t, fixture.owner, "pro@"+fixture.pair.slug+".example.test")
	edit := map[string]any{"version": "0", "amount_cents": 100}
	for _, test := range []struct {
		method, suffix string
		body           map[string]any
	}{{http.MethodPatch, "", edit}, {http.MethodPost, "/cancellation", reasonInput("0", "Engano")}} {
		path := expensesPath + "/" + created.ID + test.suffix
		assertScheduleError(t, neighbor.request(t, test.method, path, test.body), http.StatusNotFound, "not_found")
		assertScheduleError(t, fixture.owner.request(t, test.method, expensesPath+"/"+uuid.NewString()+test.suffix, test.body), http.StatusNotFound, "not_found")
		assertScheduleError(t, professional.request(t, test.method, path, test.body), http.StatusForbidden, "forbidden")
		request := operationalBookingRequest(t, t.Context(), fixture, test.body)
		request.Method, request.URL.Path = test.method, path
		request.Header.Del("X-CSRF-Token")
		response, err := fixture.owner.client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		assertScheduleError(t, response, http.StatusForbidden, "csrf_failed")
	}
	expireAvailabilityTrialAt(t, fixture.pair, time.Now().Add(-time.Hour))
	assertScheduleError(t, sendExpenseEdit(t, fixture.owner, created.ID, "0", map[string]any{"amount_cents": 100}), http.StatusForbidden, "read_only")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, expenseActionPath(created.ID, "cancellation"), reasonInput("0", "Engano")), http.StatusForbidden, "read_only")
	assertExpenseCounts(t, fixture.pair.establishmentID, 1, 1, true)
}

func TestExpenseEditCompetesWithPaymentForTheVersion(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	created := addExpense(t, fixture.owner, nil)
	edit := func(request *http.Request) {
		request.Method, request.URL.Path = http.MethodPatch, expensesPath+"/"+created.ID
	}
	edited, paid := raceExpenseChanges(t, fixture, edit, postExpenseAction(created.ID, "payment"),
		editInput("0", map[string]any{"amount_cents": 100}), paymentInput("0", "2027-01-04"))
	if edited.StatusCode != http.StatusOK {
		edited, paid = paid, edited
	}
	assertStatus(t, edited, http.StatusOK)
	assertExpenseConflict(t, paid)
	assertExpenseCounts(t, fixture.pair.establishmentID, 1, 2, true)
}

func TestExpenseEditAndCancellationFailuresKeepTheExpense(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	created := addExpense(t, fixture.owner, nil)
	runLookupSQL(t, `CREATE FUNCTION refuse_expense_change() RETURNS trigger LANGUAGE plpgsql AS
		$$ BEGIN RAISE EXCEPTION 'refused for the test'; END; $$`)
	t.Cleanup(func() {
		if _, err := integrationPool.Exec(context.Background(), "DROP FUNCTION IF EXISTS refuse_expense_change() CASCADE"); err != nil {
			t.Error(err)
		}
	})
	runLookupSQL(t, `CREATE TRIGGER refuse_expense_change BEFORE INSERT ON expense_changes
		FOR EACH ROW EXECUTE FUNCTION refuse_expense_change()`)
	assertScheduleError(t, sendExpenseEdit(t, fixture.owner, created.ID, "0", map[string]any{"amount_cents": 100}), http.StatusInternalServerError, "internal_error")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, expenseActionPath(created.ID, "cancellation"), reasonInput("0", "Engano")), http.StatusInternalServerError, "internal_error")
	if page := readExpenses(t, fixture.owner, "status=planned"); len(page.Expenses) != 1 || page.Expenses[0] != created {
		t.Fatalf("expense changed after the failures: %+v", page.Expenses)
	}
}
