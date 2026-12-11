package appointments

import (
	"context"
	"fmt"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/auth"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (service *AgendaService) walkInHistory(ctx context.Context, principal auth.Principal, id uuid.UUID, limit, offset int) (agendaHistoryPage, error) {
	tenant, professional, err := resolveAgendaScope(principal, uuid.NullUUID{})
	if err != nil {
		return agendaHistoryPage{}, err
	}
	if err := validateAgendaPagination(limit, offset); err != nil {
		return agendaHistoryPage{}, err
	}
	return service.store.readWalkInHistory(ctx, tenant, professional, id, limit, offset)
}

func (store *PostgresStore) readWalkInHistory(ctx context.Context, tenant uuid.UUID, professional uuid.NullUUID, id uuid.UUID, limit, offset int) (agendaHistoryPage, error) {
	var page agendaHistoryPage
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		queries := db.New(tx)
		establishmentID, recordID := dbUUID(tenant), dbUUID(id)
		zone, err := queries.GetOperationalAgendaTimeZone(ctx, establishmentID)
		if err != nil {
			return fmt.Errorf("read walk-in time zone: %w", err)
		}
		// Scope the record in the same snapshot as all of its history.
		if _, err := readWalkIn(ctx, queries, establishmentID, pgtype.UUID{Bytes: professional.UUID, Valid: professional.Valid}, recordID, zone); err != nil {
			return err
		}
		rows, err := queries.ListWalkInHistory(ctx, db.ListWalkInHistoryParams{
			EstablishmentID: establishmentID, WalkInID: recordID, PageSize: int32(limit + 1), PageOffset: int32(offset),
		})
		if err != nil {
			return fmt.Errorf("list walk-in history: %w", err)
		}
		page = agendaHistoryPage{TimeZone: zone, Items: make([]agendaHistoryItem, 0, min(len(rows), limit)), HasMore: len(rows) > limit}
		for _, row := range rows[:min(len(rows), limit)] {
			page.Items = append(page.Items, agendaHistoryItem{
				ID: row.ID, Kind: row.Kind, ChangedAt: row.ChangedAt.Time.UTC(),
				Source: "staff", ActorRole: row.ActorRole, ActorName: row.ActorName, Reason: row.Reason,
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
