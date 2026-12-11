package appointments

import (
	"context"
	"errors"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/auth"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type agendaHistoryPage struct {
	TimeZone string
	Items    []agendaHistoryItem
	HasMore  bool
}

type agendaHistoryItem struct {
	ID            string
	Kind          string
	ChangedAt     time.Time
	Source        string
	ActorRole     string
	ActorName     string
	PreviousState string
	NewState      string
	Reason        string
	Before        agendaHistorySlot
	After         agendaHistorySlot
	Receipt       agendaHistoryReceipt // The voided receipt, or the one before a correction.
	NewReceipt    agendaHistoryReceipt
}

type agendaHistoryReceipt struct {
	ChargedAmountCents    int32
	PaymentMethod         string // Empty when the service was free.
	CommissionAmountCents int32
}

type agendaHistorySlot struct {
	StartsAt, EndsAt              time.Time
	ProfessionalName, ServiceName string
	BookingTerms
}

func (service *AgendaService) history(ctx context.Context, principal auth.Principal, appointment uuid.UUID, limit, offset int) (agendaHistoryPage, error) {
	tenant, professional, err := resolveAgendaScope(principal, uuid.NullUUID{})
	if err != nil {
		return agendaHistoryPage{}, err
	}
	if err := validateAgendaPagination(limit, offset); err != nil {
		return agendaHistoryPage{}, err
	}
	return service.store.readAgendaHistory(ctx, tenant, professional, appointment, limit, offset)
}

func (store *PostgresStore) readAgendaHistory(ctx context.Context, tenant uuid.UUID, professional uuid.NullUUID, appointment uuid.UUID, limit, offset int) (agendaHistoryPage, error) {
	var page agendaHistoryPage
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		queries := db.New(tx)
		establishmentID, appointmentID := dbUUID(tenant), dbUUID(appointment)
		// Scope the current reservation in the same snapshot as all of its history.
		_, err := queries.GetAgendaReservation(ctx, db.GetAgendaReservationParams{
			EstablishmentID: establishmentID, AppointmentID: appointmentID,
			ProfessionalID: pgtype.UUID{Bytes: professional.UUID, Valid: professional.Valid},
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return errAgendaAppointmentNotFound
		}
		if err != nil {
			return err
		}
		zone, err := queries.GetOperationalAgendaTimeZone(ctx, establishmentID)
		if err != nil {
			return err
		}
		rows, err := queries.ListOperationalAppointmentHistory(ctx, db.ListOperationalAppointmentHistoryParams{
			EstablishmentID: establishmentID, AppointmentID: appointmentID,
			PageSize: int32(limit + 1), PageOffset: int32(offset),
		})
		if err != nil {
			return err
		}
		page = agendaHistoryPage{
			TimeZone: zone, Items: make([]agendaHistoryItem, 0, min(len(rows), limit)), HasMore: len(rows) > limit,
		}
		for _, row := range rows[:min(len(rows), limit)] {
			page.Items = append(page.Items, agendaHistoryItem{
				ID: row.ID, Kind: row.Kind, ChangedAt: row.ChangedAt.Time.UTC(),
				Source: row.Source, ActorRole: row.ActorRole, ActorName: row.ActorName,
				PreviousState: row.PreviousState, NewState: row.NewState, Reason: row.Reason,
				Before: agendaHistorySlot{
					StartsAt: row.PreviousStartsAt.Time.UTC(), EndsAt: row.PreviousEndsAt.Time.UTC(),
					ProfessionalName: row.PreviousProfessionalName, ServiceName: row.PreviousServiceName,
					BookingTerms: BookingTerms{PriceCents: row.PreviousPriceCents, DurationMinutes: row.PreviousDurationMinutes},
				},
				After: agendaHistorySlot{
					StartsAt: row.NewStartsAt.Time.UTC(), EndsAt: row.NewEndsAt.Time.UTC(),
					ProfessionalName: row.NewProfessionalName, ServiceName: row.NewServiceName,
					BookingTerms: BookingTerms{PriceCents: row.NewPriceCents, DurationMinutes: row.NewDurationMinutes},
				},
				Receipt: agendaHistoryReceipt{
					ChargedAmountCents: row.PreviousChargedAmountCents, PaymentMethod: row.PreviousPaymentMethod,
					CommissionAmountCents: row.PreviousCommissionAmountCents,
				},
				NewReceipt: agendaHistoryReceipt{
					ChargedAmountCents: row.NewChargedAmountCents, PaymentMethod: row.NewPaymentMethod,
					CommissionAmountCents: row.NewCommissionAmountCents,
				},
			})
		}
		return nil
	})
	return page, err
}
