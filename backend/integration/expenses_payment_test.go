//go:build integration

package integration_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func expenseActionPath(id, action string) string {
	return expensesPath + "/" + id + "/" + action
}

func paymentInput(version, date string) map[string]any {
	return map[string]any{"version": version, "paid_date": date}
}

func reasonInput(version, reason string) map[string]any {
	return map[string]any{"version": version, "reason": reason}
}

func changeExpense(t *testing.T, app *testApplication, id, action string, body map[string]any) expenseBody {
	t.Helper()
	return decodeExpense(t, app.request(t, http.MethodPost, expenseActionPath(id, action), body), http.StatusOK)
}

func assertExpenseConflict(t *testing.T, response *http.Response) {
	t.Helper()
	assertScheduleError(t, response, http.StatusConflict, "expense_changed")
}

// assertLastExpenseChange compares kind, reason, versions, and the previous and new status and paid date.
func assertLastExpenseChange(t *testing.T, id, expected string) {
	t.Helper()
	var actual string
	err := integrationPool.QueryRow(t.Context(), `SELECT concat_ws('|', expense_changes.kind, COALESCE(reason, '-'), previous_version, new_version,
			previous_status, COALESCE(previous_paid_date::text, '-'), new_status, COALESCE(new_paid_date::text, '-'))
		FROM expense_changes JOIN users ON users.id = changed_by AND users.role = 'owner'
		WHERE expense_id = $1 ORDER BY new_version DESC LIMIT 1`, id).Scan(&actual)
	if err != nil || actual != expected {
		t.Fatalf("last change = %q, want %q (error %v)", actual, expected, err)
	}
}

func TestOwnerPaysAndRevertsAnExpense(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	created := addExpense(t, fixture.owner, nil)
	// Two days later the expense is overdue.
	fixture.clock.Add(int64((48 * time.Hour).Seconds()))

	paid := changeExpense(t, fixture.owner, created.ID, "payment", paymentInput(created.Version, "2027-01-05"))
	if paid.Status != "paid" || paid.PaidDate != "2027-01-05" || paid.PlannedDate != created.PlannedDate || paid.Overdue || paid.Version == created.Version ||
		paid.AmountCents != created.AmountCents || paid.Description != created.Description {
		t.Fatalf("unexpected paid expense: %+v", paid)
	}
	assertLastExpenseChange(t, created.ID, "paid|-|0|1|planned|-|paid|2027-01-05")

	reverted := changeExpense(t, fixture.owner, created.ID, "payment-reversal", reasonInput(paid.Version, "  Pagamento não compensou  "))
	if reverted.Status != "planned" || reverted.PaidDate != "" || reverted.PlannedDate != created.PlannedDate || !reverted.Overdue {
		t.Fatalf("unexpected reverted expense: %+v", reverted)
	}
	assertLastExpenseChange(t, created.ID, "payment_reverted|Pagamento não compensou|1|2|paid|2027-01-05|planned|-")

	if again := changeExpense(t, fixture.owner, created.ID, "payment", paymentInput(reverted.Version, "2027-01-06")); again.PaidDate != "2027-01-06" {
		t.Fatalf("unexpected second payment: %+v", again)
	}
	assertExpenseCounts(t, fixture.pair.establishmentID, 1, 4, true)
}

func TestExpensePaymentReplayLastsWhileTheResultIsCurrent(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	created := addExpense(t, fixture.owner, nil)
	payment := paymentInput(created.Version, "2027-01-04")
	paid := changeExpense(t, fixture.owner, created.ID, "payment", payment)
	if replay := changeExpense(t, fixture.owner, created.ID, "payment", payment); replay != paid {
		t.Fatalf("replay = %+v, want %+v", replay, paid)
	}
	assertExpenseConflict(t, fixture.owner.request(t, http.MethodPost, expenseActionPath(created.ID, "payment"), paymentInput(created.Version, "2027-01-03")))
	assertExpenseConflict(t, fixture.owner.request(t, http.MethodPost, expenseActionPath(created.ID, "payment"), paymentInput(paid.Version, "2027-01-04")))
	assertExpenseConflict(t, fixture.owner.request(t, http.MethodPost, expenseActionPath(created.ID, "payment"), paymentInput("99", "2027-01-04")))

	reversal := reasonInput(paid.Version, "Engano")
	reverted := changeExpense(t, fixture.owner, created.ID, "payment-reversal", reversal)
	if replay := changeExpense(t, fixture.owner, created.ID, "payment-reversal", reversal); replay != reverted {
		t.Fatalf("replay = %+v, want %+v", replay, reverted)
	}
	assertExpenseConflict(t, fixture.owner.request(t, http.MethodPost, expenseActionPath(created.ID, "payment-reversal"), reasonInput(paid.Version, "Outro motivo")))
	assertExpenseConflict(t, fixture.owner.request(t, http.MethodPost, expenseActionPath(created.ID, "payment-reversal"), reasonInput(reverted.Version, "Engano")))
	// The first payment was undone, so it is no longer the current result.
	assertExpenseConflict(t, fixture.owner.request(t, http.MethodPost, expenseActionPath(created.ID, "payment"), payment))
	assertExpenseCounts(t, fixture.pair.establishmentID, 1, 3, true)

	// Only who made the change can recover it.
	if _, err := integrationPool.Exec(t.Context(), "UPDATE expense_changes SET changed_by = $1 WHERE expense_id = $2 AND new_version = 2",
		fixture.pair.professionalID, created.ID); err != nil {
		t.Fatal(err)
	}
	assertExpenseConflict(t, fixture.owner.request(t, http.MethodPost, expenseActionPath(created.ID, "payment-reversal"), reversal))
}

func TestExpensePaymentRefusesInvalidRequests(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	created := addExpense(t, fixture.owner, nil)
	for _, test := range []struct {
		action, field, code string
		body                map[string]any
	}{
		{"payment", "version", "invalid_version", map[string]any{"paid_date": "2027-01-04"}},
		{"payment", "version", "invalid_version", paymentInput("-1", "2027-01-04")},
		{"payment", "version", "invalid_version", paymentInput("01", "2027-01-04")},
		{"payment", "version", "invalid_version", map[string]any{"version": 0, "paid_date": "2027-01-04"}},
		{"payment", "paid_date", "required", map[string]any{"version": "0"}},
		{"payment", "paid_date", "invalid_date", paymentInput("0", "2027-02-30")},
		{"payment", "paid_date", "invalid_date", map[string]any{"version": "0", "paid_date": nil}},
		{"payment", "paid_date", "future_paid_date", paymentInput("0", "2027-01-05")},
		{"payment", "paid_date", "early_paid_date", paymentInput("0", "0026-12-12")},
		{"payment-reversal", "version", "invalid_version", map[string]any{"reason": "Engano"}},
		{"payment-reversal", "reason", "invalid_reason", map[string]any{"version": "0"}},
		{"payment-reversal", "reason", "invalid_reason", reasonInput("0", " \n ")},
		{"payment-reversal", "reason", "invalid_reason", reasonInput("0", "a\x00b")},
	} {
		assertExpenseFieldError(t, fixture.owner.request(t, http.MethodPost, expenseActionPath(created.ID, test.action), test.body),
			http.StatusBadRequest, "validation_failed", test.field, test.code)
	}
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, expenseActionPath(created.ID, "payment"),
		map[string]any{"version": "0", "paid_date": "2027-01-04", "reason": "x"}), http.StatusBadRequest, "invalid_request")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, expenseActionPath(created.ID, "payment-reversal"),
		reasonInput("0", strings.Repeat("a", 9000))), http.StatusRequestEntityTooLarge, "request_too_large")
	assertExpenseCounts(t, fixture.pair.establishmentID, 1, 1, true)
}

func TestExpensePaymentEnforcesScopeAndAccess(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	created := addExpense(t, fixture.owner, nil)
	neighbor := newNeighborOwner(t, fixture.owner)
	professional := agendaProfessional(t, fixture.owner, "pro@"+fixture.pair.slug+".example.test")
	for action, body := range map[string]map[string]any{"payment": paymentInput("0", "2027-01-04"), "payment-reversal": reasonInput("0", "Engano")} {
		path := expenseActionPath(created.ID, action)
		assertScheduleError(t, neighbor.request(t, http.MethodPost, path, body), http.StatusNotFound, "not_found")
		assertScheduleError(t, fixture.owner.request(t, http.MethodPost, expenseActionPath(uuid.NewString(), action), body), http.StatusNotFound, "not_found")
		assertScheduleError(t, professional.request(t, http.MethodPost, path, body), http.StatusForbidden, "forbidden")
		request := operationalBookingRequest(t, t.Context(), fixture, body)
		request.URL.Path = path
		request.Header.Del("X-CSRF-Token")
		response, err := fixture.owner.client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		assertScheduleError(t, response, http.StatusForbidden, "csrf_failed")
	}
	expireAvailabilityTrialAt(t, fixture.pair, time.Now().Add(-time.Hour))
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, expenseActionPath(created.ID, "payment"), paymentInput("0", "2027-01-04")), http.StatusForbidden, "read_only")
	assertExpenseCounts(t, fixture.pair.establishmentID, 1, 1, true)
}

// raceExpenseChanges sends both requests while the owner is locked, so they compete for the same version.
func raceExpenseChanges(t *testing.T, fixture publicBookingFixture, first, second func(*http.Request), firstBody, secondBody map[string]any) (*http.Response, *http.Response) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	gate, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback(context.Background())
	if _, err := gate.Exec(ctx, "SELECT id FROM users WHERE establishment_id = $1 AND role = 'owner' FOR UPDATE", fixture.pair.establishmentID); err != nil {
		t.Fatal(err)
	}
	start := func(target func(*http.Request), body map[string]any) <-chan scheduleRequestResult {
		request := operationalBookingRequest(t, ctx, fixture, body)
		target(request)
		return startScheduleRequest(fixture.owner.client, request)
	}
	one, other := start(first, firstBody), start(second, secondBody)
	waitForBlockedDatabaseQueryCount(t, ctx, "LockAgendaOwnerForWrite", 2)
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return finishScheduleRequest(t, ctx, one), finishScheduleRequest(t, ctx, other)
}

func postExpenseAction(id, action string) func(*http.Request) {
	return func(request *http.Request) { request.URL.Path = expenseActionPath(id, action) }
}

func TestConcurrentExpensePaymentsKeepOneResult(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	created := addExpense(t, fixture.owner, nil)
	pay := postExpenseAction(created.ID, "payment")
	one, other := raceExpenseChanges(t, fixture, pay, pay, paymentInput("0", "2027-01-04"), paymentInput("0", "2027-01-03"))
	if one.StatusCode != http.StatusOK {
		one, other = other, one
	}
	paid := decodeExpense(t, one, http.StatusOK)
	assertExpenseConflict(t, other)

	// Reversing and paying again with the same version: paying a paid expense is never accepted.
	reversed, repaid := raceExpenseChanges(t, fixture, postExpenseAction(created.ID, "payment-reversal"), pay,
		reasonInput(paid.Version, "Engano"), paymentInput(paid.Version, "2027-01-02"))
	assertStatus(t, reversed, http.StatusOK)
	assertExpenseConflict(t, repaid)
	assertExpenseCounts(t, fixture.pair.establishmentID, 1, 3, true)
}

func TestExpensePaymentFailureKeepsThePlannedExpense(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	created := addExpense(t, fixture.owner, nil)
	runLookupSQL(t, `CREATE FUNCTION refuse_expense_change() RETURNS trigger LANGUAGE plpgsql AS
		$$ BEGIN RAISE EXCEPTION 'refused for the test'; END; $$`)
	remove := func() {
		if _, err := integrationPool.Exec(context.Background(), "DROP FUNCTION IF EXISTS refuse_expense_change() CASCADE"); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(remove)
	runLookupSQL(t, `CREATE TRIGGER refuse_expense_change BEFORE INSERT ON expense_changes
		FOR EACH ROW EXECUTE FUNCTION refuse_expense_change()`)
	input := paymentInput(created.Version, "2027-01-04")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, expenseActionPath(created.ID, "payment"), input), http.StatusInternalServerError, "internal_error")
	if page := readExpenses(t, fixture.owner, "status=planned"); len(page.Expenses) != 1 || page.Expenses[0] != created {
		t.Fatalf("expense changed after the failure: %+v", page.Expenses)
	}
	remove()
	changeExpense(t, fixture.owner, created.ID, "payment", input)
}

func TestExpensePaymentUsesTheDayAfterWaiting(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	created := addExpense(t, fixture.owner, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	gate, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback(context.Background())
	if _, err := gate.Exec(ctx, "SELECT id FROM establishments WHERE id = $1 FOR UPDATE", fixture.pair.establishmentID); err != nil {
		t.Fatal(err)
	}
	request := operationalBookingRequest(t, ctx, fixture, paymentInput(created.Version, "2027-01-05"))
	request.URL.Path = expenseActionPath(created.ID, "payment")
	pending := startScheduleRequest(fixture.owner.client, request)
	waitForBlockedDatabaseQuery(t, ctx, "LockEstablishmentOperationalWrite")
	fixture.clock.Add(int64((24 * time.Hour).Seconds()))
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if paid := decodeExpense(t, finishScheduleRequest(t, ctx, pending), http.StatusOK); paid.PaidDate != "2027-01-05" {
		t.Fatalf("unexpected payment: %+v", paid)
	}
}
