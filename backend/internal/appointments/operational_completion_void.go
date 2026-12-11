package appointments

import (
	"context"
	"errors"
	"fmt"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/auth"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type agendaCompletionVoid struct {
	Reference agendaAppointmentReference
	Reason    string
}

func (service *AgendaService) voidCompletion(ctx context.Context, principal auth.Principal, input agendaCompletionVoid) (agendaBookingConfirmation, error) {
	if principal.Role != "owner" {
		return agendaBookingConfirmation{}, errAgendaForbidden
	}
	scope, err := agendaWriteScope(principal)
	if err != nil {
		return agendaBookingConfirmation{}, err
	}
	return service.store.voidAgendaCompletion(ctx, scope, input, service.now, service.access.RequireWriteWithStore)
}

func (store *PostgresStore) voidAgendaCompletion(ctx context.Context, scope agendaBookingScope, input agendaCompletionVoid, now func() time.Time, requireWrite agendaWriteCheck) (agendaBookingConfirmation, error) {
	return store.writeAgendaAppointment(ctx, scope, input.Reference.ID, requireWrite, func(queries *db.Queries, tenant, actor pgtype.UUID, target lockedAgendaWriteTarget) error {
		return applyAgendaCompletionVoid(ctx, queries, tenant, actor, target.reservation, input, now)
	})
}

func applyAgendaCompletionVoid(ctx context.Context, queries *db.Queries, tenant, actor pgtype.UUID, reservation db.GetAgendaReservationRow, input agendaCompletionVoid, now func() time.Time) error {
	if reservation.State != "completed" {
		return errReschedulingVersionChanged
	}
	if reservation.ScheduleVersion != input.Reference.Version {
		recovered, err := isCurrentCompletionVoid(ctx, queries, tenant, actor, reservation, input)
		if err != nil {
			return err
		}
		if recovered {
			return nil
		}
		return errReschedulingVersionChanged
	}
	voided, err := voidCurrentServiceRecord(ctx, queries, tenant, actor, reservation, input.Reason, now())
	if err != nil {
		return err
	}
	if !voided {
		return errReschedulingVersionChanged
	}
	return advanceCompletedAppointment(ctx, queries, tenant, reservation)
}

// The expected version, actor, and reason must still identify the void for the completed appointment.
func isCurrentCompletionVoid(ctx context.Context, queries *db.Queries, tenant, actor pgtype.UUID, reservation db.GetAgendaReservationRow, input agendaCompletionVoid) (bool, error) {
	if reservation.ScheduleVersion != input.Reference.Version+1 {
		return false, nil
	}
	_, err := queries.GetCurrentServiceRecord(ctx, db.GetCurrentServiceRecordParams{EstablishmentID: tenant, AppointmentID: reservation.ID})
	if err == nil {
		return false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, fmt.Errorf("read current service record: %w", err)
	}
	void, err := queries.GetServiceRecordVoidForVersion(ctx, db.GetServiceRecordVoidForVersionParams{
		EstablishmentID: tenant, AppointmentID: reservation.ID, ScheduleVersion: reservation.ScheduleVersion,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read service record void: %w", err)
	}
	return void.VoidedBy == actor && void.VoidReason.String == input.Reason, nil
}

// voidCurrentServiceRecord reports false when the appointment has no current record.
func voidCurrentServiceRecord(ctx context.Context, queries *db.Queries, tenant, actor pgtype.UUID, reservation db.GetAgendaReservationRow, reason string, at time.Time) (bool, error) {
	written, err := queries.VoidCurrentServiceRecord(ctx, db.VoidCurrentServiceRecordParams{
		EstablishmentID: tenant, AppointmentID: reservation.ID, VoidedAt: dbTime(at), VoidedBy: actor,
		VoidReason:            pgtype.Text{String: reason, Valid: true},
		VoidedScheduleVersion: reservation.ScheduleVersion + 1,
	})
	if err != nil {
		return false, fmt.Errorf("void service record: %w", err)
	}
	return written == 1, nil
}
