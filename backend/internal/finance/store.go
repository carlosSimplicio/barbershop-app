package finance

import (
	"context"
	"fmt"
	"time"

	db "barbershop-app/backend/db/generated"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStore struct {
	pool *pgxpool.Pool
}

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

// readRecords reads the time zone, the indicators and the page in one snapshot, so the totals always
// describe the same records the page was taken from.
func (store *PostgresStore) readRecords(ctx context.Context, scope recordsScope, now func() time.Time) (RecordsPage, error) {
	var page RecordsPage
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		queries := db.New(tx)
		tenant := pgtype.UUID{Bytes: scope.Tenant, Valid: true}
		period, zone, err := readFinancialPeriod(ctx, queries, tenant, scope.Period, now)
		if err != nil {
			return err
		}
		professional := pgtype.UUID{Bytes: scope.ProfessionalID.UUID, Valid: scope.ProfessionalID.Valid}
		start, end := pgtype.Date{Time: period.Start, Valid: true}, pgtype.Date{Time: period.End, Valid: true}
		totals, err := queries.SummarizeFinancialRecords(ctx, db.SummarizeFinancialRecordsParams{
			EstablishmentID: tenant, ProfessionalID: professional, StartDate: start, EndDate: end, TimeZone: zone,
		})
		if err != nil {
			return fmt.Errorf("summarize financial records: %w", err)
		}
		rows, err := queries.ListFinancialRecords(ctx, db.ListFinancialRecordsParams{
			EstablishmentID: tenant, ProfessionalID: professional, StartDate: start, EndDate: end, TimeZone: zone,
			PageLimit: int32(scope.Limit), PageOffset: int32(scope.Offset),
		})
		if err != nil {
			return fmt.Errorf("list financial records: %w", err)
		}
		page = RecordsPage{
			Period: period, TimeZone: zone, Offset: scope.Offset, HasMore: len(rows) > scope.Limit,
			Summary: newSummary(totals.CompletedCount, totals.RevenueCents, totals.CommissionCents),
			Records: make([]Record, 0, min(len(rows), scope.Limit)),
		}
		for _, row := range rows[:min(len(rows), scope.Limit)] {
			page.Records = append(page.Records, recordFromRow(row))
		}
		return nil
	})
	return page, err
}

func readFinancialPeriod(ctx context.Context, queries *db.Queries, tenant pgtype.UUID, requested *Period, now func() time.Time) (Period, string, error) {
	zone, err := queries.GetFinancialRecordsTimeZone(ctx, tenant)
	if err != nil {
		return Period{}, "", fmt.Errorf("read financial records time zone: %w", err)
	}
	if requested != nil {
		return *requested, zone, nil
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		return Period{}, "", fmt.Errorf("load financial records time zone: %w", err)
	}
	return DefaultPeriod(now(), location), zone, nil
}

func recordFromRow(row db.ListFinancialRecordsRow) Record {
	record := Record{
		ID: row.ID.Bytes, ProfessionalID: row.ProfessionalID.Bytes, ProfessionalName: row.ProfessionalName,
		ServiceID: row.ServiceID.Bytes, ServiceName: row.ServiceName, ClientName: row.ClientName.String,
		OccurredAt: row.OccurredAt.Time.UTC(), CompletedAt: row.CompletedAt.Time.UTC(),
		ChargedAmountCents: row.ChargedAmountCents, PaymentMethod: row.PaymentMethod.String,
		CommissionAmountCents: row.CommissionAmountCents,
	}
	if row.AppointmentID.Valid {
		record.AppointmentID = uuid.NullUUID{UUID: row.AppointmentID.Bytes, Valid: true}
	}
	if row.VoidedAt.Valid {
		voidedAt := row.VoidedAt.Time.UTC()
		record.VoidedAt = &voidedAt
	}
	return record
}
