package expenses

import (
	"context"
	"errors"
	"fmt"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/auth"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type historyQuery struct {
	ExpenseID uuid.UUID
	Limit     int
	Offset    int
}

type historyItem struct {
	ID        uuid.UUID
	Kind      string
	ChangedAt time.Time
	ActorRole string
	Reason    string
	Before    *expense // Nil for the creation. Only the recorded values are set.
	After     expense
}

type historyPage struct {
	TimeZone string
	Items    []historyItem
	HasMore  bool
}

// history stays available in read-only mode.
func (service *Service) history(ctx context.Context, principal auth.Principal, query historyQuery) (historyPage, error) {
	tenant, err := ownerTenant(principal)
	if err != nil {
		return historyPage{}, err
	}
	if err := validatePage(query.Limit, query.Offset); err != nil {
		return historyPage{}, err
	}
	return service.store.readHistory(ctx, tenant, query)
}

func (store *PostgresStore) readHistory(ctx context.Context, tenant uuid.UUID, query historyQuery) (historyPage, error) {
	var page historyPage
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		queries := db.New(tx)
		_, err := queries.GetExpense(ctx, db.GetExpenseParams{EstablishmentID: dbUUID(tenant), ID: dbUUID(query.ExpenseID)})
		if errors.Is(err, pgx.ErrNoRows) {
			return errExpenseNotFound
		}
		if err != nil {
			return fmt.Errorf("read expense of the history: %w", err)
		}
		zone, err := queries.GetFinancialRecordsTimeZone(ctx, dbUUID(tenant))
		if err != nil {
			return fmt.Errorf("read expense history time zone: %w", err)
		}
		rows, err := queries.ListExpenseHistory(ctx, db.ListExpenseHistoryParams{
			EstablishmentID: dbUUID(tenant), ExpenseID: dbUUID(query.ExpenseID), PageLimit: int32(query.Limit), PageOffset: int32(query.Offset),
		})
		if err != nil {
			return fmt.Errorf("list expense history: %w", err)
		}
		count := min(len(rows), query.Limit)
		page = historyPage{TimeZone: zone, HasMore: len(rows) > query.Limit, Items: make([]historyItem, 0, count)}
		for _, row := range rows[:count] {
			page.Items = append(page.Items, historyItemFromRow(row))
		}
		return nil
	})
	return page, err
}

func historyItemFromRow(row db.ListExpenseHistoryRow) historyItem {
	item := historyItem{
		ID: row.ID.Bytes, Kind: row.Kind, ChangedAt: row.ChangedAt.Time.UTC(), ActorRole: row.ActorRole, Reason: row.Reason,
		After: expense{
			Description: row.NewDescription, AmountCents: row.NewAmountCents, PlannedDate: row.NewPlannedDate.Time, PaidDate: optionalDate(row.NewPaidDate),
			Status: row.NewStatus, Category: categoryFromColumns(row.NewDefaultCategoryCode, row.NewCategoryID, row.NewCategoryName, row.NewCategoryActive),
		},
	}
	if row.HasPrevious {
		item.Before = &expense{
			Description: row.PreviousDescription, AmountCents: row.PreviousAmountCents, PlannedDate: row.PreviousPlannedDate.Time, PaidDate: optionalDate(row.PreviousPaidDate),
			Status: row.PreviousStatus, Category: categoryFromColumns(row.PreviousDefaultCategoryCode, row.PreviousCategoryID, row.PreviousCategoryName, row.PreviousCategoryActive),
		}
	}
	return item
}

func categoryFromColumns(code pgtype.Text, id pgtype.UUID, name string, active bool) category {
	// A null ID reads as the nil UUID.
	return category{DefaultCode: code.String, ID: id.Bytes, Name: name, Active: active}
}

func optionalDate(date pgtype.Date) *time.Time {
	if !date.Valid {
		return nil
	}
	return &date.Time
}
