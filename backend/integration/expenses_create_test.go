//go:build integration

package integration_test

import (
	"context"
	"maps"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
)

const expensesPath = "/api/v1/expenses"

type expenseBody struct {
	ID                 string              `json:"id"`
	Version            string              `json:"version"`
	Description        string              `json:"description"`
	Category           expenseCategoryBody `json:"category"`
	AmountCents        int                 `json:"amount_cents"`
	PlannedDate        string              `json:"planned_date"`
	PaidDate           string              `json:"paid_date"`
	Status             string              `json:"status"`
	Overdue            bool                `json:"overdue"`
	CanceledAt         *time.Time          `json:"canceled_at"`
	CancellationReason string              `json:"cancellation_reason"`
}

type expenseConfirmationBody struct {
	Expense  expenseBody `json:"expense"`
	TimeZone string      `json:"time_zone"`
}

// newExpenseBody plans an expense for 2027-01-04, the civil day of publicBookingFixture. A nil change removes the field.
func newExpenseBody(changes map[string]any) map[string]any {
	body := map[string]any{
		"operation_key": uuid.NewString(), "description": "Aluguel fictício", "category_id": "rent",
		"amount_cents": 150000, "planned_date": "2027-01-04", "status": "planned", "time_zone": saoPauloScheduleZone,
	}
	maps.Copy(body, changes)
	maps.DeleteFunc(body, func(_ string, value any) bool { return value == nil })
	return body
}

func decodeExpense(t *testing.T, response *http.Response, status int) expenseBody {
	t.Helper()
	assertStatus(t, response, status)
	assertAvailabilityNoStore(t, response)
	var confirmation expenseConfirmationBody
	decodeJSON(t, response, &confirmation)
	if uuid.Validate(confirmation.Expense.ID) != nil || confirmation.TimeZone != saoPauloScheduleZone {
		t.Fatalf("unexpected confirmation: %+v", confirmation)
	}
	return confirmation.Expense
}

func addExpense(t *testing.T, owner *testApplication, changes map[string]any) expenseBody {
	t.Helper()
	return decodeExpense(t, owner.request(t, http.MethodPost, expensesPath, newExpenseBody(changes)), http.StatusCreated)
}

func assertExpenseCounts(t *testing.T, establishmentID string, expenses, changes int, operational bool) {
	t.Helper()
	var actualExpenses, operations, actualChanges int
	var started bool
	err := integrationPool.QueryRow(t.Context(), `SELECT
		(SELECT count(*) FROM expenses WHERE establishment_id = $1),
		(SELECT count(*) FROM expense_creation_operations WHERE establishment_id = $1),
		(SELECT count(*) FROM expense_changes WHERE establishment_id = $1),
		operational_data_started_at IS NOT NULL FROM establishments WHERE id = $1`, establishmentID).
		Scan(&actualExpenses, &operations, &actualChanges, &started)
	if err != nil || actualExpenses != expenses || operations != expenses || actualChanges != changes || started != operational {
		t.Fatalf("persistence = (%d expenses, %d operations, %d changes, operational %t), error = %v", actualExpenses, operations, actualChanges, started, err)
	}
}

func TestOwnerCreatesPlannedAndPaidExpenses(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	custom := addExpenseCategory(t, fixture.owner, "Uniformes")
	assertExpenseCounts(t, fixture.pair.establishmentID, 0, 0, false)

	planned := addExpense(t, fixture.owner, map[string]any{"description": "  Aluguel fictício "})
	if !reflect.DeepEqual(planned, expenseBody{
		ID: planned.ID, Version: "0", Description: "Aluguel fictício", AmountCents: 150000, PlannedDate: "2027-01-04", Status: "planned",
		Category: expenseCategoryBody{ID: "rent", Kind: "default", Name: "Aluguel", Active: true},
	}) {
		t.Fatalf("unexpected planned expense: %+v", planned)
	}
	paid := addExpense(t, fixture.owner, map[string]any{
		"category_id": custom.ID, "amount_cents": 999_999_999, "status": "paid", "planned_date": "2026-12-01", "paid_date": "2027-01-03",
	})
	if !reflect.DeepEqual(paid, expenseBody{
		ID: paid.ID, Version: "0", Description: "Aluguel fictício", AmountCents: 999_999_999, PlannedDate: "2026-12-01", PaidDate: "2027-01-03", Status: "paid", Category: custom,
	}) {
		t.Fatalf("unexpected paid expense: %+v", paid)
	}
	assertExpenseCounts(t, fixture.pair.establishmentID, 2, 2, true)

	var kind, status, category, author string
	var amount int
	var previous *string
	var recorded, created time.Time
	err := integrationPool.QueryRow(t.Context(), `SELECT change.kind, change.new_status, change.new_category_id::text, change.new_amount_cents,
		change.previous_status, change.changed_by::text, change.changed_at, expense.created_at
		FROM expense_changes AS change JOIN expenses AS expense ON expense.id = change.expense_id WHERE change.expense_id = $1`, paid.ID).
		Scan(&kind, &status, &category, &amount, &previous, &author, &recorded, &created)
	if err != nil || kind != "created" || status != "paid" || category != custom.ID || amount != 999_999_999 || previous != nil ||
		author == fixture.pair.professionalID || !recorded.Equal(fixture.now) || !created.Equal(fixture.now) {
		t.Fatalf("history = %s %s %s %d %v %s %v, error = %v", kind, status, category, amount, previous, author, recorded, err)
	}
	// The first expense fixes the time zone.
	assertStatus(t, fixture.owner.request(t, http.MethodPatch, "/api/v1/establishment/settings", map[string]any{"time_zone": "America/Manaus"}), http.StatusConflict)
}

func TestExpenseCreationRefusesInvalidRequests(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	inactive := addExpenseCategory(t, fixture.owner, "Inativa")
	assertStatus(t, fixture.owner.request(t, http.MethodPatch, expenseCategoriesPath+"/"+inactive.ID, map[string]any{"active": false}), http.StatusOK)
	neighbor := newNeighborOwner(t, fixture.owner)
	foreign := addExpenseCategory(t, neighbor, "Vizinha")

	for _, test := range []struct {
		field, code string
		changes     map[string]any
	}{
		{"operation_key", "invalid_operation_key", map[string]any{"operation_key": nil}},
		{"operation_key", "invalid_operation_key", map[string]any{"operation_key": uuid.Nil}},
		{"description", "invalid_description", map[string]any{"description": nil}},
		{"amount_cents", "invalid_amount", map[string]any{"amount_cents": nil}},
		{"amount_cents", "invalid_amount", map[string]any{"amount_cents": 0}},
		{"amount_cents", "invalid_amount", map[string]any{"amount_cents": 1_000_000_000}},
		{"amount_cents", "invalid_amount", map[string]any{"amount_cents": 10.5}},
		{"amount_cents", "invalid_amount", map[string]any{"amount_cents": "10"}},
		{"category_id", "category_unavailable", map[string]any{"category_id": nil}},
		{"category_id", "category_unavailable", map[string]any{"category_id": "payroll"}},
		{"category_id", "category_unavailable", map[string]any{"category_id": "re\x00nt"}},
		{"category_id", "category_unavailable", map[string]any{"category_id": uuid.NewString()}},
		{"category_id", "category_unavailable", map[string]any{"category_id": inactive.ID}},
		{"category_id", "category_unavailable", map[string]any{"category_id": foreign.ID}},
		{"status", "invalid_status", map[string]any{"status": nil}},
		{"status", "invalid_status", map[string]any{"status": "canceled"}},
		{"time_zone", "invalid_time_zone", map[string]any{"time_zone": "Invalid/Zone"}},
		{"planned_date", "invalid_date", map[string]any{"planned_date": nil}},
		{"planned_date", "invalid_date", map[string]any{"planned_date": "2027-02-30"}},
		{"planned_date", "past_planned_date", map[string]any{"planned_date": "2027-01-03"}},
		{"paid_date", "invalid_date", map[string]any{"status": "paid", "paid_date": "04/01/2027"}},
		{"paid_date", "required", map[string]any{"status": "paid"}},
		{"paid_date", "unexpected_paid_date", map[string]any{"paid_date": "2027-01-04"}},
		{"paid_date", "future_paid_date", map[string]any{"status": "paid", "paid_date": "2027-01-05"}},
		{"paid_date", "early_paid_date", map[string]any{"status": "paid", "paid_date": "0026-12-12"}},
		{"planned_date", "early_planned_date", map[string]any{"status": "paid", "paid_date": "2027-01-04", "planned_date": "0026-12-12"}},
	} {
		t.Run(test.field+" "+test.code, func(t *testing.T) {
			assertExpenseFieldError(t, fixture.owner.request(t, http.MethodPost, expensesPath, newExpenseBody(test.changes)), http.StatusBadRequest, "validation_failed", test.field, test.code)
		})
	}
	withNull := newExpenseBody(nil)
	withNull["paid_date"] = nil
	assertExpenseFieldError(t, fixture.owner.request(t, http.MethodPost, expensesPath, withNull), http.StatusBadRequest, "validation_failed", "paid_date", "invalid_date")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, expensesPath, newExpenseBody(map[string]any{"payment_method": "pix"})), http.StatusBadRequest, "invalid_request")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, expensesPath, newExpenseBody(map[string]any{"time_zone": "America/Manaus"})), http.StatusConflict, "time_zone_changed")

	professional := agendaProfessional(t, fixture.owner, "pro@"+fixture.pair.slug+".example.test")
	assertScheduleError(t, professional.request(t, http.MethodPost, expensesPath, newExpenseBody(nil)), http.StatusForbidden, "forbidden")
	withoutCSRF := fixture.start(t, t.Context(), newExpenseBody(nil))
	withoutCSRF.URL.Path = expensesPath
	response, err := fixture.owner.client.Do(withoutCSRF)
	if err != nil {
		t.Fatal(err)
	}
	assertScheduleError(t, response, http.StatusForbidden, "csrf_failed")
	expireAvailabilityTrialAt(t, fixture.pair, time.Now().Add(-time.Hour))
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, expensesPath, newExpenseBody(nil)), http.StatusForbidden, "read_only")
	assertExpenseCounts(t, fixture.pair.establishmentID, 0, 0, false)
}

func TestExpenseCreationReplayReturnsTheCurrentExpense(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	category := addExpenseCategory(t, fixture.owner, "Uniformes")
	body := newExpenseBody(map[string]any{"category_id": category.ID})
	first := decodeExpense(t, fixture.owner.request(t, http.MethodPost, expensesPath, body), http.StatusCreated)

	// The attempt is recovered after midnight and after its category is deactivated.
	tomorrow := fixture.now.Add(24 * time.Hour)
	includeAvailabilityTrialTime(t, fixture.pair, tomorrow)
	fixture.clock.Store(tomorrow.Unix())
	assertStatus(t, fixture.owner.request(t, http.MethodPatch, expenseCategoriesPath+"/"+category.ID, map[string]any{"active": false}), http.StatusOK)
	replay := decodeExpense(t, fixture.owner.request(t, http.MethodPost, expensesPath, body), http.StatusCreated)
	first.Overdue, first.Category.Active = true, false
	if !reflect.DeepEqual(first, replay) {
		t.Fatalf("unexpected replay: %+v / %+v", first, replay)
	}
	changed := maps.Clone(body)
	changed["amount_cents"] = 1
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, expensesPath, changed), http.StatusConflict, "operation_conflict")
	assertExpenseCounts(t, fixture.pair.establishmentID, 1, 1, true)

	// Keys belong to one establishment.
	neighbor := newNeighborOwner(t, fixture.owner)
	includeAvailabilityTrialTime(t, availabilityPair{establishmentID: authenticatedEstablishmentID(t, neighbor)}, tomorrow)
	foreign := maps.Clone(body)
	foreign["category_id"], foreign["planned_date"] = "rent", "2027-01-05"
	if other := decodeExpense(t, neighbor.request(t, http.MethodPost, expensesPath, foreign), http.StatusCreated); other.ID == first.ID {
		t.Fatal("an operation key recovered another establishment's expense")
	}
}

func TestConcurrentExpenseAttemptsCreateOneRecord(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	body := newExpenseBody(nil)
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
	start := func() <-chan scheduleRequestResult {
		request := operationalBookingRequest(t, ctx, fixture, body)
		request.URL.Path = expensesPath
		return startScheduleRequest(fixture.owner.client, request)
	}
	first, second := start(), start()
	waitForBlockedDatabaseQueryCount(t, ctx, "LockEstablishmentOperationalWrite", 2)
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	left := decodeExpense(t, finishScheduleRequest(t, ctx, first), http.StatusCreated)
	right := decodeExpense(t, finishScheduleRequest(t, ctx, second), http.StatusCreated)
	if !reflect.DeepEqual(left, right) {
		t.Fatalf("concurrent attempts diverged: %+v / %+v", left, right)
	}
	assertExpenseCounts(t, fixture.pair.establishmentID, 1, 1, true)
}

func TestExpenseCreationSeesTimeZoneChangedWhileWaiting(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	gate, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback(context.Background())
	if _, err := gate.Exec(ctx, "UPDATE establishments SET time_zone = 'America/Manaus' WHERE id = $1", fixture.pair.establishmentID); err != nil {
		t.Fatal(err)
	}
	request := operationalBookingRequest(t, ctx, fixture, newExpenseBody(nil))
	request.URL.Path = expensesPath
	pending := startScheduleRequest(fixture.owner.client, request)
	waitForBlockedDatabaseQuery(t, ctx, "LockEstablishmentOperationalWrite")
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	assertScheduleError(t, finishScheduleRequest(t, ctx, pending), http.StatusConflict, "time_zone_changed")
	assertExpenseCounts(t, fixture.pair.establishmentID, 0, 0, false)
}

func TestExpenseCreationRefusesCategoryDeactivatedWhileWaiting(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	category := addExpenseCategory(t, fixture.owner, "Uniformes")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	gate, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback(context.Background())
	if _, err := gate.Exec(ctx, "UPDATE expense_categories SET active = false WHERE id = $1", category.ID); err != nil {
		t.Fatal(err)
	}
	request := operationalBookingRequest(t, ctx, fixture, newExpenseBody(map[string]any{"category_id": category.ID}))
	request.URL.Path = expensesPath
	pending := startScheduleRequest(fixture.owner.client, request)
	waitForBlockedDatabaseQuery(t, ctx, "LockActiveExpenseCategory")
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	assertExpenseFieldError(t, finishScheduleRequest(t, ctx, pending), http.StatusBadRequest, "validation_failed", "category_id", "category_unavailable")
	assertExpenseCounts(t, fixture.pair.establishmentID, 0, 0, false)
}

func TestExpenseCreationChecksTheAuthorAndTheDayAfterWaiting(t *testing.T) {
	for _, test := range []struct {
		name, lock, blocked string
		meanwhile           func(*testing.T, publicBookingFixture)
		assert              func(*testing.T, *http.Response)
	}{
		{
			name: "credential replaced", blocked: "LockAgendaOwnerForWrite",
			lock: "UPDATE users SET credential_version = credential_version + 1 WHERE establishment_id = $1 AND role = 'owner'",
			assert: func(t *testing.T, response *http.Response) {
				assertScheduleError(t, response, http.StatusUnauthorized, "authentication_required")
			},
		},
		{
			name: "day turned", blocked: "LockEstablishmentOperationalWrite",
			lock:      "SELECT id FROM establishments WHERE id = $1 FOR UPDATE",
			meanwhile: func(_ *testing.T, fixture publicBookingFixture) { fixture.clock.Add(int64((24 * time.Hour).Seconds())) },
			assert: func(t *testing.T, response *http.Response) {
				assertExpenseFieldError(t, response, http.StatusBadRequest, "validation_failed", "planned_date", "past_planned_date")
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newPublicBookingFixture(t)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			gate, err := integrationPool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer gate.Rollback(context.Background())
			if _, err := gate.Exec(ctx, test.lock, fixture.pair.establishmentID); err != nil {
				t.Fatal(err)
			}
			request := operationalBookingRequest(t, ctx, fixture, newExpenseBody(nil))
			request.URL.Path = expensesPath
			pending := startScheduleRequest(fixture.owner.client, request)
			waitForBlockedDatabaseQuery(t, ctx, test.blocked)
			if test.meanwhile != nil {
				test.meanwhile(t, fixture)
			}
			if err := gate.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			test.assert(t, finishScheduleRequest(t, ctx, pending))
			assertExpenseCounts(t, fixture.pair.establishmentID, 0, 0, false)
		})
	}
}
