//go:build integration

package integration_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	db "barbershop-app/backend/db/generated"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type expensesPageBody struct {
	Status    string        `json:"status"`
	Expenses  []expenseBody `json:"expenses"`
	Today     string        `json:"today"`
	TimeZone  string        `json:"time_zone"`
	StartDate string        `json:"start_date"`
	EndDate   string        `json:"end_date"`
	CanWrite  bool          `json:"can_write"`
	Limit     int           `json:"limit"`
	Offset    int           `json:"offset"`
	HasMore   bool          `json:"has_more"`
}

func readExpenses(t *testing.T, app *testApplication, query string) expensesPageBody {
	t.Helper()
	response := app.request(t, http.MethodGet, expensesPath+"?"+query, nil)
	assertStatus(t, response, http.StatusOK)
	assertAvailabilityNoStore(t, response)
	var page expensesPageBody
	decodeJSON(t, response, &page)
	return page
}

type expenseSeed struct {
	id            string // Two digits that complete the identifier.
	planned, paid string
	canceledAt    time.Time
}

func expenseSeedID(suffix string) string {
	return "00000000-0000-4000-8000-0000000000" + suffix
}

func seedExpense(t *testing.T, establishmentID string, seed expenseSeed) {
	t.Helper()
	status := "planned"
	if seed.paid != "" {
		status = "paid"
	}
	canceledAt := pgtype.Timestamptz{Time: seed.canceledAt, Valid: !seed.canceledAt.IsZero()}
	if canceledAt.Valid {
		status = "canceled"
	}
	if _, err := integrationPool.Exec(t.Context(), `INSERT INTO expenses
		(id, establishment_id, description, default_category_code, amount_cents, planned_date, paid_date, status, created_by, created_at,
		 canceled_at, canceled_by, cancellation_reason)
		SELECT $1, $2, 'Conta fictícia', 'water', 1000, $3::text::date, NULLIF($4, '')::date, $5, owner.id, now(),
			$6::timestamptz, CASE WHEN $6::timestamptz IS NOT NULL THEN owner.id END, CASE WHEN $6::timestamptz IS NOT NULL THEN 'Lançada por engano' END
		FROM users AS owner WHERE owner.establishment_id = $2 AND owner.role = 'owner'`,
		expenseSeedID(seed.id), establishmentID, seed.planned, seed.paid, status, canceledAt); err != nil {
		t.Fatal(err)
	}
}

func assertExpensePage(t *testing.T, page expensesPageBody, hasMore bool, suffixes ...string) {
	t.Helper()
	ids, expected := []string{}, []string{}
	for _, item := range page.Expenses {
		if item.Status != page.Status {
			t.Fatalf("%s expense in the %s list", item.Status, page.Status)
		}
		ids = append(ids, item.ID)
	}
	for _, suffix := range suffixes {
		expected = append(expected, expenseSeedID(suffix))
	}
	if !reflect.DeepEqual(ids, expected) || page.HasMore != hasMore {
		t.Fatalf("expenses = %v (more %t), want %v (more %t)", ids, page.HasMore, expected, hasMore)
	}
}

func TestExpenseListsFollowTheStatusAndTheCivilDay(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	canceledAt := fixture.now.Add(-time.Hour)
	for _, seed := range []expenseSeed{
		{id: "01", planned: "2027-01-05"}, {id: "02", planned: "2027-01-03"}, {id: "03", planned: "2027-01-04"}, {id: "04", planned: "2027-01-04"},
		{id: "11", planned: "2027-01-10", paid: "2026-12-31"}, {id: "12", planned: "2027-01-10", paid: "2027-01-01"},
		{id: "13", planned: "2020-01-10", paid: "2027-01-04"}, {id: "14", planned: "2027-01-10", paid: "2027-01-04"},
		{id: "21", planned: "2027-01-01", canceledAt: canceledAt}, {id: "22", planned: "2027-01-02", canceledAt: canceledAt},
		{id: "23", planned: "2027-01-09", paid: "2027-01-02", canceledAt: canceledAt.Add(-time.Hour)},
	} {
		seedExpense(t, fixture.pair.establishmentID, seed)
	}
	neighbor := newNeighborOwner(t, fixture.owner)
	seedExpense(t, authenticatedEstablishmentID(t, neighbor), expenseSeed{id: "99", planned: "2027-01-04"})

	planned := readExpenses(t, fixture.owner, "status=planned")
	assertExpensePage(t, planned, false, "02", "03", "04", "01")
	if planned.Today != "2027-01-04" || planned.TimeZone != saoPauloScheduleZone || !planned.CanWrite || planned.StartDate != "" || planned.EndDate != "" ||
		planned.Limit != 20 || planned.Offset != 0 {
		t.Fatalf("unexpected page: %+v", planned)
	}
	overdue := func(page expensesPageBody) []bool {
		values := []bool{}
		for _, item := range page.Expenses {
			values = append(values, item.Overdue)
		}
		return values
	}
	if got := overdue(planned); !reflect.DeepEqual(got, []bool{true, false, false, false}) {
		t.Fatalf("overdue = %v", got)
	}
	// Midnight in São Paulo is 03:00 UTC.
	midnight := time.Date(2027, time.January, 5, 3, 0, 0, 0, time.UTC)
	fixture.clock.Store(midnight.Add(-time.Second).Unix())
	if got := overdue(readExpenses(t, fixture.owner, "status=planned")); !reflect.DeepEqual(got, []bool{true, false, false, false}) {
		t.Fatalf("overdue before midnight = %v", got)
	}
	fixture.clock.Store(midnight.Unix())
	if page := readExpenses(t, fixture.owner, "status=planned"); page.Today != "2027-01-05" || !reflect.DeepEqual(overdue(page), []bool{true, true, true, false}) {
		t.Fatalf("after midnight = %+v", page)
	}
	fixture.clock.Store(fixture.now.Unix())

	assertExpensePage(t, readExpenses(t, fixture.owner, "status=planned&limit=2"), true, "02", "03")
	assertExpensePage(t, readExpenses(t, fixture.owner, "status=planned&limit=2&offset=2"), false, "04", "01")
	assertExpensePage(t, readExpenses(t, fixture.owner, "status=planned&offset=4"), false)

	paid := readExpenses(t, fixture.owner, "status=paid")
	assertExpensePage(t, paid, false, "14", "13", "12")
	if paid.StartDate != "2027-01-01" || paid.EndDate != "2027-01-04" || paid.Expenses[1].Overdue || paid.Expenses[1].PaidDate != "2027-01-04" ||
		paid.Expenses[0].Category != (expenseCategoryBody{ID: "water", Kind: "default", Name: "Água", Active: true}) {
		t.Fatalf("unexpected paid page: %+v", paid)
	}
	assertExpensePage(t, readExpenses(t, fixture.owner, "status=paid&start_date=2026-12-31&end_date=2027-01-01"), false, "12", "11")
	assertExpensePage(t, readExpenses(t, fixture.owner, "status=paid&limit=1"), true, "14")
	assertExpensePage(t, readExpenses(t, fixture.owner, "status=paid&limit=1&offset=1"), true, "13")

	canceled := readExpenses(t, fixture.owner, "status=canceled")
	assertExpensePage(t, canceled, false, "22", "21", "23")
	if last := canceled.Expenses[2]; last.PaidDate != "2027-01-02" || last.CancellationReason != "Lançada por engano" || last.CanceledAt == nil || !last.CanceledAt.Equal(canceledAt.Add(-time.Hour)) {
		t.Fatalf("unexpected canceled expense: %+v", last)
	}

	assertExpensePage(t, readExpenses(t, neighbor, "status=planned"), false, "99")
	expireAvailabilityTrialAt(t, fixture.pair, time.Now().Add(-time.Hour))
	if page := readExpenses(t, fixture.owner, "status=planned"); page.CanWrite || len(page.Expenses) != 4 {
		t.Fatalf("unexpected read-only page: %+v", page)
	}
}

func TestExpenseListsShowTheCurrentCustomCategory(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	category := addExpenseCategory(t, fixture.owner, "Uniformes")
	expected := map[string]string{
		"planned": addExpense(t, fixture.owner, map[string]any{"category_id": category.ID}).ID,
		"paid":    addExpense(t, fixture.owner, map[string]any{"category_id": category.ID, "status": "paid", "paid_date": "2027-01-04"}).ID,
		// Canceled below, directly in the database.
		"canceled": addExpense(t, fixture.owner, map[string]any{"category_id": category.ID}).ID,
	}
	if _, err := integrationPool.Exec(t.Context(), `UPDATE expenses SET status = 'canceled', canceled_at = now(), canceled_by = created_by,
		cancellation_reason = 'Lançada por engano' WHERE id = $1`, expected["canceled"]); err != nil {
		t.Fatal(err)
	}
	assertStatus(t, fixture.owner.request(t, http.MethodPatch, expenseCategoriesPath+"/"+category.ID, map[string]any{"name": "Fardamento", "active": false}), http.StatusOK)
	for status, id := range expected {
		page := readExpenses(t, fixture.owner, "status="+status)
		if len(page.Expenses) != 1 || page.Expenses[0].ID != id ||
			page.Expenses[0].Category != (expenseCategoryBody{ID: category.ID, Kind: "custom", Name: "Fardamento", Active: false}) {
			t.Errorf("unexpected %s page: %+v", status, page.Expenses)
		}
	}
}

func TestExpenseListRefusesInvalidQueriesAndProfessionals(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	for _, test := range []struct{ query, field, code string }{
		{"status=overdue", "status", "invalid_status"},
		{"status=", "status", "invalid_status"},
		{"status=planned&start_date=2027-01-01&end_date=2027-01-02", "start_date", "unexpected_period"},
		{"status=canceled&end_date=2027-01-02", "end_date", "unexpected_period"},
		{"status=paid&start_date=2027-01-01", "end_date", "required"},
		{"status=paid&end_date=2027-01-01", "start_date", "required"},
		{"status=paid&start_date=2027-01-02&end_date=2027-01-01", "end_date", "invalid_period"},
		{"status=paid&start_date=2026-01-01&end_date=2027-01-02", "end_date", "period_too_long"},
		{"status=paid&start_date=2027-02-30&end_date=2027-03-01", "start_date", "invalid_date"},
		{"status=paid&start_date=2027-01-01&end_date=", "end_date", "invalid_date"},
		{"status=paid&limit=101", "limit", "invalid_limit"},
		{"status=planned&offset=-1", "offset", "invalid_offset"},
	} {
		t.Run(test.query, func(t *testing.T) {
			assertExpenseFieldError(t, fixture.owner.request(t, http.MethodGet, expensesPath+"?"+test.query, nil), http.StatusBadRequest, "validation_failed", test.field, test.code)
		})
	}
	for _, query := range []string{"", "?status=paid&start_date=%zz"} {
		assertExpenseFieldError(t, fixture.owner.request(t, http.MethodGet, expensesPath+query, nil), http.StatusBadRequest, "validation_failed", "query", "invalid_query")
	}
	professional := agendaProfessional(t, fixture.owner, "pro@"+fixture.pair.slug+".example.test")
	assertScheduleError(t, professional.request(t, http.MethodGet, expensesPath+"?"+url.Values{"status": {"planned"}}.Encode(), nil), http.StatusForbidden, "forbidden")
}

func TestExpenseListsSeekThroughTheirIndexes(t *testing.T) {
	resetDatabase(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	tx, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	fixture := createAppointmentSchemaFixture(t, ctx, tx)
	other := createAppointmentSchemaFixture(t, ctx, tx)
	if _, err := tx.Exec(ctx, `INSERT INTO expenses
		(establishment_id, description, default_category_code, amount_cents, planned_date, paid_date, status, created_by, created_at,
		 canceled_at, canceled_by, cancellation_reason)
		SELECT tenant.id, 'Conta', 'rent', 100, DATE '2020-01-01' + item % 2000,
			CASE WHEN item % 3 = 1 THEN DATE '2020-01-01' + item % 2000 END, (ARRAY['planned', 'paid', 'canceled'])[item % 3 + 1], tenant.actor, now(),
			CASE WHEN item % 3 = 2 THEN now() - item * interval '1 hour' END, CASE WHEN item % 3 = 2 THEN tenant.actor END, CASE WHEN item % 3 = 2 THEN 'Motivo' END
		FROM (VALUES ($1::uuid, $2::uuid), ($3::uuid, $4::uuid)) AS tenant (id, actor), generate_series(1, 6000) AS item`,
		fixture.tenant, fixture.professional, other.tenant, other.professional); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "ANALYZE expenses"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "SET LOCAL plan_cache_mode = force_generic_plan"); err != nil {
		t.Fatal(err)
	}
	queries := db.New(tx)
	tenant := pgtype.UUID{Bytes: fixture.tenant, Valid: true}
	start, end := pgtype.Date{Time: time.Date(2020, 3, 1, 0, 0, 0, 0, time.UTC), Valid: true}, pgtype.Date{Time: time.Date(2020, 3, 31, 0, 0, 0, 0, time.UTC), Valid: true}
	if rows, err := queries.ListPlannedExpenses(ctx, db.ListPlannedExpensesParams{EstablishmentID: tenant, PageLimit: 20}); err != nil || len(rows) != 21 {
		t.Fatalf("planned rows = %d, error = %v", len(rows), err)
	}
	if rows, err := queries.ListPaidExpenses(ctx, db.ListPaidExpensesParams{EstablishmentID: tenant, StartDate: start, EndDate: end, PageLimit: 20}); err != nil || len(rows) != 21 {
		t.Fatalf("paid rows = %d, error = %v", len(rows), err)
	}
	if rows, err := queries.ListCanceledExpenses(ctx, db.ListCanceledExpensesParams{EstablishmentID: tenant, PageLimit: 20}); err != nil || len(rows) != 21 {
		t.Fatalf("canceled rows = %d, error = %v", len(rows), err)
	}
	for _, test := range []struct {
		query, index string
		arguments    []any
	}{
		{"ListPlannedExpenses", "expenses_planned_idx", []any{tenant, 20, 0}},
		{"ListPaidExpenses", "expenses_paid_idx", []any{tenant, start, end, 20, 0}},
		{"ListCanceledExpenses", "expenses_canceled_idx", []any{tenant, 20, 0}},
	} {
		var prepared string
		if err := tx.QueryRow(ctx, "SELECT name FROM pg_prepared_statements WHERE statement LIKE '-- name: ' || $1 || ' :many%'", test.query).Scan(&prepared); err != nil {
			t.Fatal(err)
		}
		placeholders := make([]string, len(test.arguments))
		for index := range placeholders {
			placeholders[index] = fmt.Sprintf("$%d", index+1)
		}
		rows, err := tx.Query(ctx, "EXPLAIN (COSTS OFF) EXECUTE "+pgx.Identifier{prepared}.Sanitize()+"("+strings.Join(placeholders, ",")+")",
			append([]any{pgx.QueryExecModeSimpleProtocol}, test.arguments...)...)
		if err != nil {
			t.Fatal(err)
		}
		lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		if plan := strings.Join(lines, "\n"); !strings.Contains(plan, test.index) || strings.Contains(plan, "Seq Scan on expenses") || strings.Contains(plan, "Sort") {
			t.Errorf("%s does not read in index order:\n%s", test.query, plan)
		}
	}
}
