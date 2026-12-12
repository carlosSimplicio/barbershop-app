//go:build integration

package integration_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	db "barbershop-app/backend/db/generated"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
)

const expensesMigrationVersion = 36

type expenseFixture struct {
	tenant, actor                  uuid.UUID
	defaultCategory, ownCategory   any
	amount, version                int
	status                         string
	paidDate                       any
	canceledAt, canceledBy, reason any
}

func newExpenseFixture(fixture appointmentSchemaFixture) expenseFixture {
	return expenseFixture{tenant: fixture.tenant, actor: fixture.professional, defaultCategory: "rent", amount: 150000, status: "planned"}
}

func (row expenseFixture) insert(ctx context.Context, database db.DBTX) (uuid.UUID, error) {
	var id uuid.UUID
	err := database.QueryRow(ctx, `INSERT INTO expenses
		(establishment_id, description, default_category_code, category_id, amount_cents, planned_date, paid_date,
		 status, version, created_by, created_at, canceled_at, canceled_by, cancellation_reason)
		VALUES ($1, 'Conta fictícia', $2, $3, $4, '2030-01-10', $5::text::date, $6, $7, $8, now(), $9, $10, $11) RETURNING id`,
		row.tenant, row.defaultCategory, row.ownCategory, row.amount, row.paidDate, row.status, row.version, row.actor,
		row.canceledAt, row.canceledBy, row.reason).Scan(&id)
	return id, err
}

// expenseChangeFixture describes one history entry. Only its state, dates and reason vary between tests.
type expenseChangeFixture struct {
	kind                       string
	actor                      uuid.UUID
	previousVersion            any
	newVersion                 int
	previousStatus, newStatus  any
	previousPaidDate, paidDate any
	reason                     any
	previousCategory           any
	newCategory                any
	previousOwnCategory        any
	newOwnCategory             any
}

func (row expenseChangeFixture) insert(ctx context.Context, database db.DBTX, tenant, expense uuid.UUID) error {
	var previousDescription, previousAmount, previousPlannedDate any
	if row.previousStatus != nil {
		previousDescription, previousAmount, previousPlannedDate = "Conta fictícia", 150000, "2030-01-10"
	}
	_, err := database.Exec(ctx, `INSERT INTO expense_changes
		(establishment_id, expense_id, kind, changed_by, changed_at, reason, previous_version, new_version,
		 previous_description, previous_default_category_code, previous_amount_cents, previous_planned_date, previous_paid_date, previous_status,
		 new_description, new_default_category_code, new_amount_cents, new_planned_date, new_paid_date, new_status,
		 previous_category_id, new_category_id)
		VALUES ($1, $2, $3, $4, now(), $5, $6, $7, $8, $9, $10, $11::text::date, $12::text::date, $13,
		 'Conta fictícia', $14, 150000, '2030-01-10', $15::text::date, $16, $17, $18)`,
		tenant, expense, row.kind, row.actor, row.reason, row.previousVersion, row.newVersion,
		previousDescription, row.previousCategory, previousAmount, previousPlannedDate, row.previousPaidDate, row.previousStatus,
		row.newCategory, row.paidDate, row.newStatus, row.previousOwnCategory, row.newOwnCategory)
	return err
}

func createExpenseCategory(t *testing.T, ctx context.Context, database db.DBTX, tenant uuid.UUID, key string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := database.QueryRow(ctx, `INSERT INTO expense_categories (establishment_id, name, name_key) VALUES ($1, $2, $2) RETURNING id`, tenant, key).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestExpensesMigrationSeedsCategoriesAndProtectsRecords(t *testing.T) {
	ctx := t.Context()
	pool, database, directory := newMigrationTestDatabase(t, ctx)
	migrate := func(version int64) {
		t.Helper()
		if err := goose.UpToContext(ctx, database, directory, version); err != nil {
			t.Fatal(err)
		}
	}
	rollback := func() error {
		return goose.DownToContext(ctx, database, directory, expensesMigrationVersion-1)
	}
	migrate(expensesMigrationVersion - 1)
	fixture := createAppointmentSchemaFixture(t, ctx, pool)
	migrate(expensesMigrationVersion)

	rows, err := pool.Query(ctx, "SELECT code, name FROM expense_default_categories ORDER BY position")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var categories [][2]string
	for rows.Next() {
		var category [2]string
		if err := rows.Scan(&category[0], &category[1]); err != nil {
			t.Fatal(err)
		}
		categories = append(categories, category)
	}
	expected := [][2]string{
		{"rent", "Aluguel"}, {"water", "Água"}, {"electricity", "Energia"}, {"internet_phone", "Internet/telefone"},
		{"supplies", "Materiais e insumos"}, {"maintenance", "Manutenção"}, {"marketing", "Marketing"},
		{"taxes_fees", "Impostos e taxas"}, {"other", "Outros"},
	}
	if rows.Err() != nil || !reflect.DeepEqual(categories, expected) {
		t.Fatalf("default categories = %v, error = %v", categories, rows.Err())
	}

	if err := rollback(); err != nil {
		t.Fatalf("rollback without records: %v", err)
	}
	migrate(expensesMigrationVersion)
	category := createExpenseCategory(t, ctx, pool, fixture.tenant, "própria")
	if err := rollback(); err == nil || !strings.Contains(err.Error(), "cannot roll back while expenses or custom categories exist") {
		t.Fatalf("rollback did not protect custom categories: %v", err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM expense_categories WHERE id = $1", category); err != nil {
		t.Fatal(err)
	}
	if _, err := newExpenseFixture(fixture).insert(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := rollback(); err == nil || !strings.Contains(err.Error(), "cannot roll back while expenses or custom categories exist") {
		t.Fatalf("rollback did not protect expenses: %v", err)
	}
}

func TestExpenseSchemaRefusesInconsistentData(t *testing.T) {
	resetDatabase(t)
	ctx := t.Context()
	fixture := createAppointmentSchemaFixture(t, ctx, integrationPool)
	other := createAppointmentSchemaFixture(t, ctx, integrationPool)
	own := createExpenseCategory(t, ctx, integrationPool, fixture.tenant, "própria")
	foreign := createExpenseCategory(t, ctx, integrationPool, other.tenant, "própria")
	_, err := integrationPool.Exec(ctx, `INSERT INTO expense_categories (establishment_id, name, name_key) VALUES ($1, 'PRÓPRIA', 'própria')`, fixture.tenant)
	assertAppointmentDatabaseError(t, err, "23505")

	cancel := func(row *expenseFixture) {
		row.status, row.canceledAt, row.canceledBy, row.reason = "canceled", time.Now(), row.actor, "Motivo"
	}
	for _, test := range []struct {
		name   string
		change func(*expenseFixture)
		code   string // Empty when the row is valid.
	}{
		{"planned", func(*expenseFixture) {}, ""},
		{"own category", func(row *expenseFixture) { row.defaultCategory, row.ownCategory = nil, own }, ""},
		{"paid", func(row *expenseFixture) { row.status, row.paidDate = "paid", "2030-01-09" }, ""},
		{"canceled before payment", cancel, ""},
		{"canceled after payment", func(row *expenseFixture) { cancel(row); row.paidDate = "2030-01-09" }, ""},
		{"no category", func(row *expenseFixture) { row.defaultCategory = nil }, "23514"},
		{"two categories", func(row *expenseFixture) { row.ownCategory = own }, "23514"},
		{"unknown default category", func(row *expenseFixture) { row.defaultCategory = "payroll" }, "23503"},
		{"foreign category", func(row *expenseFixture) { row.defaultCategory, row.ownCategory = nil, foreign }, "23503"},
		{"foreign author", func(row *expenseFixture) { row.actor = other.professional }, "23503"},
		{"foreign cancellation author", func(row *expenseFixture) { cancel(row); row.canceledBy = other.professional }, "23503"},
		{"unknown status", func(row *expenseFixture) { row.status = "overdue" }, "23514"},
		{"zero amount", func(row *expenseFixture) { row.amount = 0 }, "23514"},
		{"negative version", func(row *expenseFixture) { row.version = -1 }, "23514"},
		{"planned with payment date", func(row *expenseFixture) { row.paidDate = "2030-01-09" }, "23514"},
		{"paid without payment date", func(row *expenseFixture) { row.status = "paid" }, "23514"},
		{"canceled without author", func(row *expenseFixture) { cancel(row); row.canceledBy = nil }, "23514"},
		{"canceled without instant", func(row *expenseFixture) { cancel(row); row.canceledAt = nil }, "23514"},
		{"canceled without reason", func(row *expenseFixture) { cancel(row); row.reason = nil }, "23514"},
		{"planned with cancellation", func(row *expenseFixture) { cancel(row); row.status = "planned" }, "23514"},
	} {
		t.Run(test.name, func(t *testing.T) {
			row := newExpenseFixture(fixture)
			test.change(&row)
			_, err := row.insert(ctx, integrationPool)
			if test.code == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			assertAppointmentDatabaseError(t, err, test.code)
		})
	}
}

func TestExpenseHistoryAcceptsOnlyAuditedTransitions(t *testing.T) {
	resetDatabase(t)
	ctx := t.Context()
	fixture := createAppointmentSchemaFixture(t, ctx, integrationPool)
	other := createAppointmentSchemaFixture(t, ctx, integrationPool)
	own := createExpenseCategory(t, ctx, integrationPool, fixture.tenant, "própria")
	foreignCategory := createExpenseCategory(t, ctx, integrationPool, other.tenant, "própria")
	const paidDate = "2030-01-09"
	created := expenseChangeFixture{kind: "created", newStatus: "planned", newCategory: "rent"}
	between := func(kind, previous, next string, reason any) expenseChangeFixture {
		row := expenseChangeFixture{kind: kind, previousVersion: 0, newVersion: 1, previousStatus: previous, newStatus: next, reason: reason, previousCategory: "rent", newCategory: "rent"}
		if previous == "paid" {
			row.previousPaidDate = paidDate
		}
		if next == "paid" {
			row.paidDate = paidDate
		}
		return row
	}
	with := func(row expenseChangeFixture, change func(*expenseChangeFixture)) expenseChangeFixture {
		change(&row)
		return row
	}
	for _, test := range []struct {
		name string
		row  expenseChangeFixture
		code string
	}{
		{"created", created, ""},
		{"created paid", with(created, func(row *expenseChangeFixture) { row.newStatus, row.paidDate = "paid", paidDate }), ""},
		{"edited planned", between("edited", "planned", "planned", nil), ""},
		{"edited paid", between("edited", "paid", "paid", nil), ""},
		{"paid", between("paid", "planned", "paid", nil), ""},
		{"payment reverted", between("payment_reverted", "paid", "planned", "Motivo"), ""},
		{"canceled planned", between("canceled", "planned", "canceled", "Motivo"), ""},
		{"canceled paid", with(between("canceled", "paid", "canceled", "Motivo"), func(row *expenseChangeFixture) { row.paidDate = paidDate }), ""},
		{"own categories", with(between("edited", "planned", "planned", nil), func(row *expenseChangeFixture) {
			row.previousCategory, row.previousOwnCategory, row.newCategory, row.newOwnCategory = nil, own, nil, own
		}), ""},
		{"foreign previous category", with(between("edited", "planned", "planned", nil), func(row *expenseChangeFixture) {
			row.previousCategory, row.previousOwnCategory = nil, foreignCategory
		}), "23503"},
		{"foreign new category", with(between("edited", "planned", "planned", nil), func(row *expenseChangeFixture) {
			row.newCategory, row.newOwnCategory = nil, foreignCategory
		}), "23503"},
		{"no new category", with(created, func(row *expenseChangeFixture) { row.newCategory = nil }), "23514"},
		{"two new categories", with(created, func(row *expenseChangeFixture) { row.newOwnCategory = own }), "23514"},
		{"unknown kind", between("deleted", "planned", "planned", nil), "23514"},
		{"planned with payment date", with(created, func(row *expenseChangeFixture) { row.paidDate = paidDate }), "23514"},
		{"created canceled", with(created, func(row *expenseChangeFixture) { row.newStatus = "canceled" }), "23514"},
		{"created with previous version", with(created, func(row *expenseChangeFixture) { row.previousVersion, row.newVersion = 0, 1 }), "23514"},
		{"edited without previous values", with(created, func(row *expenseChangeFixture) { row.kind, row.previousVersion, row.newVersion = "edited", 0, 1 }), "23514"},
		{"edited without previous category", with(between("edited", "planned", "planned", nil), func(row *expenseChangeFixture) { row.previousCategory = nil }), "23514"},
		{"edited with reason", between("edited", "planned", "planned", "Motivo"), "23514"},
		{"edited across states", between("edited", "planned", "paid", nil), "23514"},
		{"paid with reason", between("paid", "planned", "paid", "Motivo"), "23514"},
		{"paid twice", between("paid", "paid", "paid", nil), "23514"},
		{"reverted without reason", between("payment_reverted", "paid", "planned", nil), "23514"},
		{"canceled without reason", between("canceled", "planned", "canceled", nil), "23514"},
		{"restored", between("edited", "canceled", "planned", nil), "23514"},
		{"paid without payment date", with(between("paid", "planned", "paid", nil), func(row *expenseChangeFixture) { row.paidDate = nil }), "23514"},
		{"skipped version", with(between("paid", "planned", "paid", nil), func(row *expenseChangeFixture) { row.newVersion = 2 }), "23514"},
		{"foreign author", with(created, func(row *expenseChangeFixture) { row.actor = other.professional }), "23503"},
	} {
		t.Run(test.name, func(t *testing.T) {
			expense, err := newExpenseFixture(fixture).insert(ctx, integrationPool)
			if err != nil {
				t.Fatal(err)
			}
			if test.row.actor == uuid.Nil {
				test.row.actor = fixture.professional
			}
			err = test.row.insert(ctx, integrationPool, fixture.tenant, expense)
			if test.code != "" {
				assertAppointmentDatabaseError(t, err, test.code)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			assertAppointmentDatabaseError(t, test.row.insert(ctx, integrationPool, fixture.tenant, expense), "23505")
		})
	}

	expense, err := newExpenseFixture(fixture).insert(ctx, integrationPool)
	if err != nil {
		t.Fatal(err)
	}
	foreign := created
	foreign.actor = other.professional
	assertAppointmentDatabaseError(t, foreign.insert(ctx, integrationPool, other.tenant, expense), "23503")

	const insertOperation = `INSERT INTO expense_creation_operations (establishment_id, operation_key, expense_id, request_digest) VALUES ($1, $2, $3, '\x01')`
	key := uuid.New()
	_, err = integrationPool.Exec(ctx, insertOperation, other.tenant, key, expense)
	assertAppointmentDatabaseError(t, err, "23503")
	if _, err := integrationPool.Exec(ctx, insertOperation, fixture.tenant, key, expense); err != nil {
		t.Fatal(err)
	}
	_, err = integrationPool.Exec(ctx, insertOperation, fixture.tenant, key, expense)
	assertAppointmentDatabaseError(t, err, "23505")
	_, err = integrationPool.Exec(ctx, "DELETE FROM expenses WHERE id = $1", expense)
	assertAppointmentDatabaseError(t, err, "23001")
}
