package appointments

import (
	"context"
	"errors"
	"fmt"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/professionals"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// agendaCompletionCorrection carries the complete corrected receipt rather than a partial change.
type agendaCompletionCorrection struct {
	Reference          agendaAppointmentReference
	ChargedAmountCents *int64
	PaymentMethod      string // Empty when the service became free.
	Reason             string
}

func (service *AgendaService) correctCompletion(ctx context.Context, principal auth.Principal, input agendaCompletionCorrection) (agendaBookingConfirmation, error) {
	if principal.Role != "owner" {
		return agendaBookingConfirmation{}, errAgendaForbidden
	}
	scope, err := agendaWriteScope(principal)
	if err != nil {
		return agendaBookingConfirmation{}, err
	}
	if input.ChargedAmountCents == nil {
		return agendaBookingConfirmation{}, errAgendaInvalidAmount
	}
	if err := validateChargedAmount(input.ChargedAmountCents); err != nil {
		return agendaBookingConfirmation{}, err
	}
	if err := validateCompletionPayment(int32(*input.ChargedAmountCents), input.PaymentMethod); err != nil {
		return agendaBookingConfirmation{}, err
	}
	return service.store.correctAgendaCompletion(ctx, scope, input, service.now, service.access.RequireWriteWithStore)
}

func (store *PostgresStore) correctAgendaCompletion(ctx context.Context, scope agendaBookingScope, input agendaCompletionCorrection, now func() time.Time, requireWrite agendaWriteCheck) (agendaBookingConfirmation, error) {
	return store.writeAgendaAppointment(ctx, scope, input.Reference.ID, requireWrite, func(queries *db.Queries, tenant, actor pgtype.UUID, target lockedAgendaWriteTarget) error {
		return applyAgendaCompletionCorrection(ctx, queries, tenant, actor, target.reservation, input, now)
	})
}

func applyAgendaCompletionCorrection(ctx context.Context, queries *db.Queries, tenant, actor pgtype.UUID, reservation db.GetAgendaReservationRow, input agendaCompletionCorrection, now func() time.Time) error {
	charged := int32(*input.ChargedAmountCents)
	if reservation.ScheduleVersion != input.Reference.Version {
		// The same actor can recover the exact correction only while it remains current.
		previous, err := queries.GetServiceRecordCorrection(ctx, db.GetServiceRecordCorrectionParams{
			EstablishmentID: tenant, AppointmentID: reservation.ID, PreviousVersion: input.Reference.Version,
		})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("read completion correction: %w", err)
		}
		if err == nil && previous.CorrectedBy == actor && previous.Reason == input.Reason &&
			previous.NewChargedAmountCents == charged && previous.NewPaymentMethod.String == input.PaymentMethod &&
			previous.NewScheduleVersion == reservation.ScheduleVersion {
			return nil
		}
		return errReschedulingVersionChanged
	}
	if reservation.State != "completed" {
		return errReschedulingVersionChanged
	}
	record, err := queries.GetCurrentServiceRecord(ctx, db.GetCurrentServiceRecordParams{
		EstablishmentID: tenant, AppointmentID: reservation.ID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return errReschedulingVersionChanged
	}
	if err != nil {
		return fmt.Errorf("read current service record: %w", err)
	}
	if record.ChargedAmountCents == charged && record.PaymentMethod.String == input.PaymentMethod {
		return nil
	}
	// The correction keeps the rule recorded at completion, even if the current configuration differs.
	rule := professionals.CommissionRuleFromColumns(record.CommissionRateBasisPoints, record.CommissionRuleAmountCents)
	if rule == nil || !rule.Valid() {
		return errors.New("recorded commission rule is invalid")
	}
	at := now()
	if err := advanceCompletedAppointment(ctx, queries, tenant, reservation); err != nil {
		return err
	}
	written, err := queries.CorrectServiceRecord(ctx, db.CorrectServiceRecordParams{
		EstablishmentID: tenant, ServiceRecordID: record.ID,
		ChargedAmountCents: charged, PaymentMethod: pgtype.Text{String: input.PaymentMethod, Valid: input.PaymentMethod != ""},
		CommissionAmountCents: rule.CommissionFor(charged),
		CorrectedBy:           actor, CorrectedAt: dbTime(at), Reason: input.Reason, PreviousVersion: reservation.ScheduleVersion,
	})
	if err != nil {
		return fmt.Errorf("correct service record: %w", err)
	}
	if written != 1 {
		return fmt.Errorf("expected one service record correction, wrote %d", written)
	}
	return nil
}

// Financial changes share the appointment version, so any other open screen must reload before acting on it.
func advanceCompletedAppointment(ctx context.Context, queries *db.Queries, tenant pgtype.UUID, reservation db.GetAgendaReservationRow) error {
	advanced, err := queries.AdvanceCompletedAppointmentVersion(ctx, db.AdvanceCompletedAppointmentVersionParams{
		EstablishmentID: tenant, AppointmentID: reservation.ID, PreviousVersion: reservation.ScheduleVersion,
	})
	if err != nil {
		return fmt.Errorf("advance completed appointment version: %w", err)
	}
	if advanced != 1 {
		return errReschedulingVersionChanged
	}
	return nil
}
