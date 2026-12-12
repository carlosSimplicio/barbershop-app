package expenses

import (
	"context"
	"errors"
	"fmt"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/finance"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// readExpenses reads the time zone, the write access and the page in one snapshot.
func (store *PostgresStore) readExpenses(ctx context.Context, tenant uuid.UUID, query listQuery, now func() time.Time, requireWrite writeCheck) (expensePage, error) {
	var page expensePage
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		queries := db.New(tx)
		zone, err := queries.GetFinancialRecordsTimeZone(ctx, dbUUID(tenant))
		if err != nil {
			return fmt.Errorf("read expenses time zone: %w", err)
		}
		location, err := time.LoadLocation(zone)
		if err != nil {
			return fmt.Errorf("load expenses time zone: %w", err)
		}
		accessErr := requireWrite(ctx, tenant.String(), entitlements.NewPostgresStore(tx))
		if accessErr != nil && !errors.Is(accessErr, entitlements.ErrReadOnly) {
			return accessErr
		}
		at := now()
		page = expensePage{Today: civilToday(at, location), TimeZone: zone, CanWrite: accessErr == nil, Period: query.Period}
		if query.Status == statusPaid && page.Period == nil {
			period := finance.DefaultPeriod(at, location)
			page.Period = &period
		}
		rows, err := listExpenseRows(ctx, queries, tenant, query, page.Period)
		if err != nil {
			return fmt.Errorf("list %s expenses: %w", query.Status, err)
		}
		count := min(len(rows), query.Limit)
		page.HasMore = len(rows) > query.Limit
		page.Expenses = make([]expense, 0, count)
		for _, row := range rows[:count] {
			page.Expenses = append(page.Expenses, expenseFromRow(row, page.Today))
		}
		return nil
	})
	return page, err
}

// listExpenseRows returns one row beyond the page limit when there are more. The queries share the columns of GetExpense.
func listExpenseRows(ctx context.Context, queries *db.Queries, tenant uuid.UUID, query listQuery, period *finance.Period) ([]db.GetExpenseRow, error) {
	limit, offset := int32(query.Limit), int32(query.Offset)
	var result []db.GetExpenseRow
	switch query.Status {
	case statusPlanned:
		rows, err := queries.ListPlannedExpenses(ctx, db.ListPlannedExpensesParams{EstablishmentID: dbUUID(tenant), PageLimit: limit, PageOffset: offset})
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			result = append(result, db.GetExpenseRow(row))
		}
	case statusPaid:
		rows, err := queries.ListPaidExpenses(ctx, db.ListPaidExpensesParams{
			EstablishmentID: dbUUID(tenant), StartDate: dbDate(&period.Start), EndDate: dbDate(&period.End), PageLimit: limit, PageOffset: offset,
		})
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			result = append(result, db.GetExpenseRow(row))
		}
	case statusCanceled:
		rows, err := queries.ListCanceledExpenses(ctx, db.ListCanceledExpensesParams{EstablishmentID: dbUUID(tenant), PageLimit: limit, PageOffset: offset})
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			result = append(result, db.GetExpenseRow(row))
		}
	default:
		return nil, fmt.Errorf("unexpected status %q", query.Status)
	}
	return result, nil
}
