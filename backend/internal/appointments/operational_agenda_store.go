package appointments

import (
	"context"
	"errors"
	"fmt"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/entitlements"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (store *PostgresStore) readAgenda(ctx context.Context, tenant uuid.UUID, query AgendaQuery, now func() time.Time, requireWrite agendaWriteCheck) (agendaPage, error) {
	var page agendaPage
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		queries := db.New(tx)
		zone, err := queries.GetOperationalAgendaTimeZone(ctx, dbUUID(tenant))
		if err != nil {
			return fmt.Errorf("read operational agenda time zone: %w", err)
		}
		asOf := now().UTC()
		var date time.Time
		if query.Date == nil {
			location, err := time.LoadLocation(zone)
			if err != nil {
				return fmt.Errorf("load operational agenda time zone: %w", err)
			}
			year, month, day := asOf.In(location).Date()
			date = time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
		} else {
			date = *query.Date
		}
		accessErr := requireWrite(ctx, tenant.String(), entitlements.NewPostgresStore(tx))
		if accessErr != nil && !errors.Is(accessErr, entitlements.ErrReadOnly) {
			return accessErr
		}
		rows, err := queries.ListOperationalAgenda(ctx, db.ListOperationalAgendaParams{
			EstablishmentID: dbUUID(tenant),
			ProfessionalID:  pgtype.UUID{Bytes: query.ProfessionalID.UUID, Valid: query.ProfessionalID.Valid},
			AppointmentID:   pgtype.UUID{Bytes: query.AppointmentID.UUID, Valid: query.AppointmentID.Valid},
			LocalDate:       pgtype.Date{Time: date, Valid: true},
			TimeZone:        zone,
			PageLimit:       int32(query.Limit),
			PageOffset:      int32(query.Offset),
		})
		if err != nil {
			return fmt.Errorf("list operational agenda: %w", err)
		}
		page = agendaPage{
			Date: date, TimeZone: zone, AsOf: asOf, Offset: query.Offset, CanWrite: accessErr == nil, HasMore: len(rows) > query.Limit,
			Appointments: make([]agendaAppointment, 0, min(len(rows), query.Limit)), WalkIns: []walkIn{},
		}
		if len(rows) > 0 {
			page.Offset = int(rows[0].PageOffset)
		}
		for _, row := range rows[:min(len(rows), query.Limit)] {
			completion := agendaCompletionFromColumns(row.ChargedAmountCents, row.PaymentMethod, row.CommissionAmountCents, row.CompletedAt, row.VoidedAt)
			if row.IsWalkIn {
				if completion == nil {
					return errors.New("walk-in has no financial record")
				}
				page.WalkIns = append(page.WalkIns, walkIn{
					ID: row.ID.Bytes, ProfessionalID: row.ProfessionalID.Bytes, ServiceID: row.ServiceID.Bytes,
					ProfessionalName: row.ProfessionalName, ServiceName: row.ServiceName, ClientName: row.ClientName.String,
					OccurredAt: row.StartsAt.Time.UTC(), RegisteredAt: row.RegisteredAt.Time.UTC(),
					Version: row.Version, PriceCents: row.PriceCents, Completion: *completion,
				})
				continue
			}
			page.Appointments = append(page.Appointments, agendaAppointment{
				ID: row.ID.Bytes, ProfessionalID: row.ProfessionalID.Bytes, ServiceID: row.ServiceID.Bytes,
				ProfessionalName: row.ProfessionalName, ServiceName: row.ServiceName, ClientName: row.ClientName.String,
				StartsAt: row.StartsAt.Time.UTC(), EndsAt: row.EndsAt.Time.UTC(), State: row.State, Version: row.Version,
				PriceCents: row.PriceCents, Completion: completion,
			})
		}
		return nil
	})
	return page, err
}

// agendaCompletionFromColumns returns nil when the appointment has no financial record.
func agendaCompletionFromColumns(charged pgtype.Int4, payment pgtype.Text, commission pgtype.Int4, completedAt, voidedAt pgtype.Timestamptz) *agendaCompletion {
	if !charged.Valid {
		return nil
	}
	completion := &agendaCompletion{
		ChargedAmountCents: charged.Int32, PaymentMethod: payment.String,
		CommissionAmountCents: commission.Int32, CompletedAt: completedAt.Time.UTC(),
	}
	if voidedAt.Valid {
		at := voidedAt.Time.UTC()
		completion.VoidedAt = &at
	}
	return completion
}
