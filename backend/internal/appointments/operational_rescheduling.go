package appointments

import (
	"context"
	"crypto/subtle"
	"encoding/json"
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

const agendaReschedulingDigestDomain = "operational-appointment-rescheduling:request"

type lockedAgendaWriteTarget struct {
	reservation db.GetAgendaReservationRow
	timeZone    string
	destination db.LockProfessionalUserRow
}

func (service *AgendaService) reschedule(ctx context.Context, principal auth.Principal, input ReschedulingInput) (agendaBookingConfirmation, error) {
	tenant, _, err := resolveAgendaScope(principal, uuid.NullUUID{UUID: input.ProfessionalID, Valid: true})
	if err != nil {
		return agendaBookingConfirmation{}, err
	}
	actor, err := uuid.Parse(principal.UserID)
	if err != nil {
		return agendaBookingConfirmation{}, errAgendaForbidden
	}
	request, err := json.Marshal([]any{tenant, actor, principal.Role, input.AppointmentID, input.Version,
		input.ProfessionalID, input.ServiceID, input.StartsAt.UTC().Format(time.RFC3339Nano), input.TimeZone,
		input.Expected.PriceCents, input.Expected.DurationMinutes})
	if err != nil {
		return agendaBookingConfirmation{}, err
	}
	scope := agendaBookingScope{
		Tenant: tenant, Actor: actor, RestrictProfessional: principal.Role == "professional", CredentialVersion: principal.CredentialVersion,
	}
	digest := service.keys.Key(agendaReschedulingDigestDomain, string(request))
	return service.store.rescheduleAgendaAppointment(ctx, scope, input, digest, service.now, service.access.RequireWriteWithStore)
}

func (store *PostgresStore) rescheduleAgendaAppointment(ctx context.Context, scope agendaBookingScope, input ReschedulingInput, digest []byte, now func() time.Time, requireWrite agendaWriteCheck) (agendaBookingConfirmation, error) {
	var result agendaBookingConfirmation
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		queries := db.New(tx)
		accessStore := entitlements.NewPostgresStore(tx)
		tenant, professional, actorID := dbUUID(scope.Tenant), dbUUID(input.ProfessionalID), dbUUID(scope.Actor)
		target, err := lockAgendaWriteTarget(ctx, queries, scope, tenant, professional, input.AppointmentID)
		if err != nil {
			return err
		}
		if err := requireWrite(ctx, scope.Tenant.String(), accessStore); err != nil {
			return err
		}
		if input.TimeZone != target.timeZone {
			return ErrTimeZoneChanged
		}
		current := target.reservation
		operation, err := queries.GetAppointmentReschedulingOperation(ctx, db.GetAppointmentReschedulingOperationParams{
			EstablishmentID: tenant, OperationKey: dbUUID(input.OperationKey),
		})
		switch {
		case err == nil:
			if operation.ChangedBy != actorID || operation.AppointmentID != current.ID || operation.ClientID != current.ClientID ||
				subtle.ConstantTimeCompare(digest, operation.RequestDigest) != 1 {
				return ErrOperationConflict
			}
			if current.State != "scheduled" || operation.NewVersion != current.ScheduleVersion {
				return errReschedulingVersionChanged
			}
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		default:
			if err := moveAgendaReservation(ctx, queries, tenant, professional, actorID, target, input, digest, now); err != nil {
				return err
			}
		}
		result, err = readAgendaBooking(ctx, queries, tenant, professional, scope.RestrictProfessional, current.ID, target.timeZone)
		if err != nil {
			return err
		}
		return requireWrite(ctx, scope.Tenant.String(), accessStore)
	})
	return result, err
}

func lockAgendaWriteTarget(ctx context.Context, queries *db.Queries, scope agendaBookingScope, tenant, professional pgtype.UUID, id uuid.UUID) (lockedAgendaWriteTarget, error) {
	parameters := db.GetAgendaReservationParams{
		EstablishmentID: tenant, AppointmentID: dbUUID(id),
		ProfessionalID: pgtype.UUID{Bytes: scope.Actor, Valid: scope.RestrictProfessional},
	}
	before, err := queries.GetAgendaReservation(ctx, parameters)
	if errors.Is(err, pgx.ErrNoRows) {
		return lockedAgendaWriteTarget{}, errAgendaAppointmentNotFound
	}
	if err != nil {
		return lockedAgendaWriteTarget{}, err
	}
	if !professional.Valid {
		professional = before.ProfessionalID
	}
	destination, err := lockReschedulingProfessionals(ctx, queries, tenant, before.ProfessionalID.Bytes, professional.Bytes)
	if err != nil {
		return lockedAgendaWriteTarget{}, err
	}
	if err := validateAgendaWriteActor(ctx, queries, tenant, scope, destination); err != nil {
		return lockedAgendaWriteTarget{}, err
	}
	establishment, err := queries.LockEstablishmentOperationalWrite(ctx, tenant)
	if err != nil {
		return lockedAgendaWriteTarget{}, err
	}
	locked, err := queries.LockAgendaReservation(ctx, db.LockAgendaReservationParams(parameters))
	if errors.Is(err, pgx.ErrNoRows) {
		return lockedAgendaWriteTarget{}, errAgendaAppointmentNotFound
	}
	if err != nil {
		return lockedAgendaWriteTarget{}, err
	}
	// The professional may have changed while taking user locks. Start again with the correct user lock set.
	if locked.ProfessionalID != before.ProfessionalID {
		return lockedAgendaWriteTarget{}, errReschedulingVersionChanged
	}
	return lockedAgendaWriteTarget{reservation: db.GetAgendaReservationRow(locked), timeZone: establishment.TimeZone, destination: destination}, nil
}

func moveAgendaReservation(ctx context.Context, queries *db.Queries, tenant, professional, actor pgtype.UUID, target lockedAgendaWriteTarget, input ReschedulingInput, digest []byte, now func() time.Time) error {
	reservation := target.reservation
	if reservation.State != "scheduled" || reservation.ScheduleVersion != input.Version {
		return errReschedulingVersionChanged
	}
	if !target.destination.Active {
		return errAgendaPairNotFound
	}
	pair, err := queries.LockPublicBookingPair(ctx, db.LockPublicBookingPairParams{
		EstablishmentID: tenant, ProfessionalID: professional, ServiceID: dbUUID(input.ServiceID),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return errAgendaPairNotFound
	}
	if err != nil {
		return err
	}
	location, err := time.LoadLocation(target.timeZone)
	if err != nil {
		return err
	}
	previous := ReschedulingReservation{
		ID: reservation.ID.Bytes, ProfessionalID: reservation.ProfessionalID.Bytes, ServiceID: reservation.ServiceID.Bytes,
		StartsAt: reservation.StartsAt.Time.UTC(), EndsAt: reservation.EndsAt.Time.UTC(), Version: reservation.ScheduleVersion,
		BookingTerms: BookingTerms{PriceCents: reservation.PriceCents, DurationMinutes: reservation.DurationMinutes},
	}
	terms := reschedulingTerms(previous, input.ServiceID, BookingTerms{PriceCents: pair.PriceCents, DurationMinutes: pair.DurationMinutes})
	at := now()
	window := availability.NewBookingWindow(at, location, nil, nil)
	slot, free, err := checkBookingSlot(ctx, queries, tenant, professional, window, input.StartsAt, terms.DurationMinutes, reservation.ID)
	if err != nil {
		return err
	}
	if terms != input.Expected {
		return TermsChangedError{Current: terms, SlotAvailable: free}
	}
	if !free {
		return ErrSlotUnavailable
	}
	if previous.ProfessionalID == input.ProfessionalID && previous.ServiceID == input.ServiceID && previous.StartsAt.Equal(slot.StartsAt) {
		return errReschedulingUnchanged
	}
	if _, err := writeReschedulingRevision(ctx, queries, tenant, previous, reservation.ClientID, actor, input, terms, slot, at, digest); err != nil {
		return err
	}
	if slot.StartsAt.Before(now()) {
		return ErrSlotUnavailable
	}
	return nil
}
