package appointments

import (
	"context"
	"errors"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/availability"
	"barbershop-app/backend/internal/entitlements"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type agendaStateChange struct {
	Reference          agendaAppointmentReference
	State              string
	Reason             *string
	PaymentMethod      string
	ChargedAmountCents *int64 // Nil charges the registered price.
	Correction         bool
}

var agendaCorrectionTargets = []string{"scheduled", "completed", "canceled", "no_show"}

var errAgendaAppointmentNotStarted = errors.New("appointment has not started")

func (service *AgendaService) cancel(ctx context.Context, principal auth.Principal, reference agendaAppointmentReference, justification string) (agendaBookingConfirmation, error) {
	reason, err := NormalizeCancellationReason(justification)
	if err != nil {
		return agendaBookingConfirmation{}, err
	}
	return service.changeState(ctx, principal, agendaStateChange{
		Reference: reference, State: "canceled", Reason: &reason,
	})
}

func (service *AgendaService) changeState(ctx context.Context, principal auth.Principal, input agendaStateChange) (agendaBookingConfirmation, error) {
	if (input.Correction || input.ChargedAmountCents != nil) && principal.Role != "owner" {
		return agendaBookingConfirmation{}, errAgendaForbidden
	}
	if err := validateChargedAmount(input.ChargedAmountCents); err != nil {
		return agendaBookingConfirmation{}, err
	}
	scope, err := agendaWriteScope(principal)
	if err != nil {
		return agendaBookingConfirmation{}, err
	}
	return service.store.changeAgendaState(ctx, scope, input, service.now, service.access.RequireWriteWithStore)
}

func agendaWriteScope(principal auth.Principal) (agendaBookingScope, error) {
	tenant, _, err := resolveAgendaScope(principal, uuid.NullUUID{})
	if err != nil {
		return agendaBookingScope{}, err
	}
	actor, err := uuid.Parse(principal.UserID)
	if err != nil {
		return agendaBookingScope{}, errAgendaForbidden
	}
	return agendaBookingScope{
		Tenant: tenant, Actor: actor, RestrictProfessional: principal.Role == "professional", CredentialVersion: principal.CredentialVersion,
	}, nil
}

func (store *PostgresStore) changeAgendaState(ctx context.Context, scope agendaBookingScope, input agendaStateChange, now func() time.Time, requireWrite agendaWriteCheck) (agendaBookingConfirmation, error) {
	return store.writeAgendaAppointment(ctx, scope, input.Reference.ID, requireWrite, func(queries *db.Queries, tenant, actor pgtype.UUID, target lockedAgendaWriteTarget) error {
		return applyAgendaStateChange(ctx, queries, tenant, actor, target, input, now)
	})
}

// writeAgendaAppointment runs apply under the agenda lock order and rechecks write access before committing.
func (store *PostgresStore) writeAgendaAppointment(ctx context.Context, scope agendaBookingScope, id uuid.UUID, requireWrite agendaWriteCheck, apply func(*db.Queries, pgtype.UUID, pgtype.UUID, lockedAgendaWriteTarget) error) (agendaBookingConfirmation, error) {
	var result agendaBookingConfirmation
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		queries := db.New(tx)
		accessStore := entitlements.NewPostgresStore(tx)
		tenant, actor := dbUUID(scope.Tenant), dbUUID(scope.Actor)
		target, err := lockAgendaWriteTarget(ctx, queries, scope, tenant, pgtype.UUID{}, id)
		if err != nil {
			return err
		}
		if err := requireWrite(ctx, scope.Tenant.String(), accessStore); err != nil {
			return err
		}
		if err := apply(queries, tenant, actor, target); err != nil {
			return err
		}
		if err := requireWrite(ctx, scope.Tenant.String(), accessStore); err != nil {
			return err
		}
		result, err = readAgendaBooking(ctx, queries, tenant, target.reservation.ProfessionalID, scope.RestrictProfessional, target.reservation.ID, target.timeZone)
		return err
	})
	return result, err
}

func applyAgendaStateChange(ctx context.Context, queries *db.Queries, tenant, actor pgtype.UUID, target lockedAgendaWriteTarget, change agendaStateChange, now func() time.Time) error {
	reservation := target.reservation
	charged := chargedAmount(change.ChargedAmountCents, reservation.PriceCents)
	var reason pgtype.Text
	if change.Reason != nil {
		reason = pgtype.Text{String: *change.Reason, Valid: true}
	}
	if reservation.ScheduleVersion != change.Reference.Version {
		// The same actor can recover the exact change only while it remains current.
		previous, err := queries.GetAgendaStateChange(ctx, db.GetAgendaStateChangeParams{
			EstablishmentID: tenant, AppointmentID: reservation.ID, PreviousVersion: change.Reference.Version,
		})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil && canChangeFrom(previous.PreviousState, change.Correction) && previous.ChangedBy == actor && previous.Reason == reason &&
			previous.NewState == change.State && reservation.State == change.State &&
			previous.NewScheduleVersion.Valid && previous.NewScheduleVersion.Int64 == reservation.ScheduleVersion {
			if change.State != "completed" {
				return nil
			}
			matches, err := completionMatchesReceipt(ctx, queries, tenant, reservation.ID, charged, change.PaymentMethod)
			if err != nil {
				return err
			}
			if matches {
				return nil
			}
		}
		return errReschedulingVersionChanged
	}
	if !canChangeFrom(reservation.State, change.Correction) {
		return errReschedulingVersionChanged
	}
	if reservation.State == change.State {
		if change.State != "completed" {
			return nil
		}
		// Only the dedicated correction may change an existing receipt.
		matches, err := completionMatchesReceipt(ctx, queries, tenant, reservation.ID, charged, change.PaymentMethod)
		if err != nil {
			return err
		}
		if !matches {
			return errReschedulingVersionChanged
		}
		return nil
	}
	at := now()
	if change.State == "no_show" || change.State == "completed" {
		if err := validateAppointmentStarted(reservation.StartsAt.Time, at); err != nil {
			return err
		}
	}
	if change.State == "completed" {
		if err := validateCompletionPayment(charged, change.PaymentMethod); err != nil {
			return err
		}
	}
	if change.State == "scheduled" {
		if err := validateAgendaRestoration(ctx, queries, tenant, target, at); err != nil {
			return err
		}
	}
	written, err := queries.ApplyAgendaStateChange(ctx, db.ApplyAgendaStateChangeParams{
		EstablishmentID: tenant, AppointmentID: reservation.ID, ChangedBy: actor, ChangedAt: dbTime(at),
		PreviousVersion: pgtype.Int8{Int64: reservation.ScheduleVersion, Valid: true},
		PreviousState:   reservation.State, NewState: change.State,
		Reason: reason,
	})
	if isScheduledOccupationConflict(err) {
		return ErrSlotUnavailable
	}
	if err != nil {
		return err
	}
	if written != 1 {
		return errReschedulingVersionChanged
	}
	if reservation.State == "completed" {
		// The record may already have been voided on its own, which keeps the original void details.
		if _, err := voidCurrentServiceRecord(ctx, queries, tenant, actor, reservation.ID, reason.String, at); err != nil {
			return err
		}
	}
	if change.State == "completed" {
		return recordAgendaCompletion(ctx, queries, tenant, actor, reservation, charged, change.PaymentMethod, at)
	}
	if change.State == "scheduled" && !reservation.StartsAt.Time.After(now()) {
		return ErrSlotUnavailable
	}
	return nil
}

func canChangeFrom(state string, correction bool) bool {
	if correction {
		return state == "canceled" || state == "no_show" || state == "completed"
	}
	return state == "scheduled"
}

func validateAgendaRestoration(ctx context.Context, queries *db.Queries, tenant pgtype.UUID, target lockedAgendaWriteTarget, at time.Time) error {
	reservation := target.reservation
	if reservation.State == "completed" || !reservation.StartsAt.Time.After(at) || !target.destination.Active {
		return ErrSlotUnavailable
	}
	_, err := queries.LockPublicBookingPair(ctx, db.LockPublicBookingPairParams{
		EstablishmentID: tenant, ProfessionalID: reservation.ProfessionalID, ServiceID: reservation.ServiceID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrSlotUnavailable
	}
	if err != nil {
		return err
	}
	zone, err := time.LoadLocation(target.timeZone)
	if err != nil {
		return err
	}
	window := availability.NewBookingWindow(at, zone, nil, nil)
	slot, free, err := checkBookingSlot(ctx, queries, tenant, reservation.ProfessionalID, window, reservation.StartsAt.Time, reservation.DurationMinutes, reservation.ID)
	if err != nil {
		return err
	}
	if !free || !slot.EndsAt.Equal(reservation.EndsAt.Time) {
		return ErrSlotUnavailable
	}
	return nil
}

func validateAppointmentStarted(start, at time.Time) error {
	if at.Before(start) {
		return errAgendaAppointmentNotStarted
	}
	return nil
}
