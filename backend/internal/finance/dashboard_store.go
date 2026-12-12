package finance

import (
	"context"
	"fmt"
	"time"

	db "barbershop-app/backend/db/generated"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (store *PostgresStore) readDashboard(ctx context.Context, tenantID uuid.UUID, query dashboardQuery, now func() time.Time) (dashboardResult, error) {
	var result dashboardResult
	// A concurrent correction or expense change must affect both the indicators and the visible rows.
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		queries := db.New(tx)
		tenant := pgtype.UUID{Bytes: tenantID, Valid: true}
		period, zone, err := readFinancialPeriod(ctx, queries, tenant, query.Period, now)
		if err != nil {
			return err
		}
		start, end := pgtype.Date{Time: period.Start, Valid: true}, pgtype.Date{Time: period.End, Valid: true}
		professional := pgtype.UUID{Bytes: query.ProfessionalID.UUID, Valid: query.ProfessionalID.Valid}
		service := pgtype.UUID{Bytes: query.ServiceID.UUID, Valid: query.ServiceID.Valid}
		payment := pgtype.Text{String: query.PaymentMethod, Valid: query.PaymentMethod != ""}
		totals, err := queries.SummarizeFinancialRecords(ctx, db.SummarizeFinancialRecordsParams{
			EstablishmentID: tenant, StartDate: start, EndDate: end, TimeZone: zone,
			ProfessionalID: professional, ServiceID: service, PaymentMethod: payment,
		})
		if err != nil {
			return fmt.Errorf("summarize dashboard records: %w", err)
		}
		rows, err := queries.ListDashboardServiceRecords(ctx, db.ListDashboardServiceRecordsParams{
			EstablishmentID: tenant, StartDate: start, EndDate: end, TimeZone: zone,
			ProfessionalID: professional, ServiceID: service, PaymentMethod: payment,
			PageLimit: int32(query.ServicePage.Limit), PageOffset: int32(query.ServicePage.Offset),
		})
		if err != nil {
			return fmt.Errorf("list dashboard records: %w", err)
		}
		count := min(len(rows), query.ServicePage.Limit)
		result = dashboardResult{
			Period: period, TimeZone: zone,
			Summary:  newSummary(totals.CompletedCount, totals.RevenueCents, totals.CommissionCents),
			Services: make([]dashboardRecord, 0, count), HasMoreServices: len(rows) > count,
		}
		for _, row := range rows[:count] {
			result.Services = append(result.Services, dashboardRecord{
				ID: row.ID.Bytes, ProfessionalID: row.ProfessionalID.Bytes, ProfessionalName: row.ProfessionalName,
				ServiceID: row.ServiceID.Bytes, ServiceName: row.ServiceName, RecognizedAt: row.CompletedAt.Time.UTC(),
				ChargedAmountCents: row.ChargedAmountCents, CommissionAmountCents: row.CommissionAmountCents,
				PaymentMethod: row.PaymentMethod.String,
			})
		}
		if query.isOverview() {
			result.Expenses, err = readDashboardExpenses(ctx, queries, tenant, start, end, query.ExpensePage, result.Summary)
		}
		return err
	})
	return result, err
}

func readDashboardExpenses(ctx context.Context, queries *db.Queries, tenant pgtype.UUID, start, end pgtype.Date, page dashboardPagination, summary Summary) (*dashboardExpenses, error) {
	total, err := queries.SumPaidExpenses(ctx, db.SumPaidExpensesParams{EstablishmentID: tenant, StartDate: start, EndDate: end})
	if err != nil {
		return nil, fmt.Errorf("summarize dashboard expenses: %w", err)
	}
	rows, err := queries.ListPaidExpenses(ctx, db.ListPaidExpensesParams{
		EstablishmentID: tenant, StartDate: start, EndDate: end, PageLimit: int32(page.Limit), PageOffset: int32(page.Offset),
	})
	if err != nil {
		return nil, fmt.Errorf("list dashboard expenses: %w", err)
	}
	count := min(len(rows), page.Limit)
	expenses := &dashboardExpenses{
		TotalCents: total, NetIncomeCents: summary.RevenueCents - summary.CommissionCents - total,
		HasMore: len(rows) > count, Items: make([]dashboardExpense, 0, count),
	}
	for _, row := range rows[:count] {
		expenses.Items = append(expenses.Items, dashboardExpense{
			ID: row.ID.Bytes, Description: row.Description, CategoryName: row.CategoryName,
			PaidDate: row.PaidDate.Time, AmountCents: row.AmountCents,
		})
	}
	return expenses, nil
}
