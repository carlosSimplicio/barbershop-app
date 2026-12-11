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

const agendaCreationDigestDomain = "operational-appointment-creation:request"

type agendaBookingConfirmation struct {
	Appointment agendaAppointment
	TimeZone    string
	Terms       BookingTerms
}

type agendaBookingScope struct {
	Tenant               uuid.UUID
	Actor                uuid.UUID
	RestrictProfessional bool
	CredentialVersion    int64
}

func (service *AgendaService) create(ctx context.Context, principal auth.Principal, input CreateInput) (agendaBookingConfirmation, error) {
	tenant, _, err := resolveAgendaScope(principal, uuid.NullUUID{UUID: input.ProfessionalID, Valid: true})
	if err != nil {
		return agendaBookingConfirmation{}, err
	}
	actor, err := uuid.Parse(principal.UserID)
	if err != nil {
		return agendaBookingConfirmation{}, errAgendaForbidden
	}
	// Stable encoding and a separate domain bind a replay to the original staff identity and request.
	request, err := json.Marshal([]any{tenant, principal.UserID, principal.Role, input.ServiceID, input.ProfessionalID,
		input.StartsAt.UTC().Format(time.RFC3339Nano), input.TimeZone, input.Expected.PriceCents, input.Expected.DurationMinutes,
		input.Client.Name, input.Client.Phone})
	if err != nil {
		return agendaBookingConfirmation{}, err
	}
	digest := service.keys.Key(agendaCreationDigestDomain, string(request))
	scope := agendaBookingScope{
		Tenant: tenant, Actor: actor, RestrictProfessional: principal.Role == "professional", CredentialVersion: principal.CredentialVersion,
	}
	return service.store.createAgendaAppointment(ctx, scope, input, digest, service.now, service.access.RequireWriteWithStore)
}

func (store *PostgresStore) createAgendaAppointment(ctx context.Context, scope agendaBookingScope, input CreateInput, digest []byte, now func() time.Time, requireWrite agendaWriteCheck) (agendaBookingConfirmation, error) {
	var result agendaBookingConfirmation
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		queries := db.New(tx)
		accessStore := entitlements.NewPostgresStore(tx)
		tenant, professional := dbUUID(scope.Tenant), dbUUID(input.ProfessionalID)
		account, establishment, err := lockAgendaWriteScope(ctx, queries, scope, tenant, professional)
		if err != nil {
			return err
		}
		if err := requireWrite(ctx, scope.Tenant.String(), accessStore); err != nil {
			return err
		}
		operation, err := queries.GetAppointmentCreation(ctx, db.GetAppointmentCreationParams{
			EstablishmentID: tenant, OperationKey: dbUUID(input.OperationKey),
		})
		switch {
		case err == nil:
			if subtle.ConstantTimeCompare(digest, operation.RequestDigest) != 1 {
				return ErrOperationConflict
			}
			result, err = readAgendaBooking(ctx, queries, tenant, professional, scope.RestrictProfessional, operation.ID, establishment.TimeZone)
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		case !account.Active:
			return ErrBookingNotFound
		default:
			result, err = writeAgendaBooking(ctx, queries, tenant, professional, establishment, input, digest, now)
		}
		if err != nil {
			return err
		}
		return requireWrite(ctx, scope.Tenant.String(), accessStore)
	})
	return result, err
}

// lockAgendaWriteScope preserves the scheduling lock order shared by public reservations, work periods and blocks.
func lockAgendaWriteScope(ctx context.Context, queries *db.Queries, scope agendaBookingScope, tenant, professional pgtype.UUID) (db.LockProfessionalUserRow, db.LockEstablishmentOperationalWriteRow, error) {
	account, err := queries.LockProfessionalUser(ctx, db.LockProfessionalUserParams{EstablishmentID: tenant, ID: professional})
	if errors.Is(err, pgx.ErrNoRows) {
		return account, db.LockEstablishmentOperationalWriteRow{}, ErrBookingNotFound
	}
	if err != nil {
		return account, db.LockEstablishmentOperationalWriteRow{}, err
	}
	if err := validateAgendaWriteActor(ctx, queries, tenant, scope, account); err != nil {
		return account, db.LockEstablishmentOperationalWriteRow{}, err
	}
	establishment, err := queries.LockEstablishmentOperationalWrite(ctx, tenant)
	return account, establishment, err
}

// Recheck credentials after the professional locks and before locking the establishment.
// Password recovery and deactivation can commit while an authorized request is waiting.
func validateAgendaWriteActor(ctx context.Context, queries *db.Queries, tenant pgtype.UUID, scope agendaBookingScope, professional db.LockProfessionalUserRow) error {
	if scope.RestrictProfessional {
		if !professional.Active || professional.CredentialVersion != scope.CredentialVersion {
			return errAgendaStalePrincipal
		}
		return nil
	}
	owner, err := queries.LockAgendaOwnerForWrite(ctx, db.LockAgendaOwnerForWriteParams{
		EstablishmentID: tenant, UserID: dbUUID(scope.Actor),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return errAgendaStalePrincipal
	}
	if err != nil {
		return err
	}
	if !owner.Active || owner.PasswordChangeRequired || owner.CredentialVersion != scope.CredentialVersion {
		return errAgendaStalePrincipal
	}
	return nil
}

func writeAgendaBooking(ctx context.Context, queries *db.Queries, tenant, professional pgtype.UUID, establishment db.LockEstablishmentOperationalWriteRow, input CreateInput, digest []byte, now func() time.Time) (agendaBookingConfirmation, error) {
	pair, err := queries.LockPublicBookingPair(ctx, db.LockPublicBookingPairParams{
		EstablishmentID: tenant, ProfessionalID: professional, ServiceID: dbUUID(input.ServiceID),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return agendaBookingConfirmation{}, ErrBookingNotFound
	}
	if err != nil {
		return agendaBookingConfirmation{}, err
	}
	if input.TimeZone != establishment.TimeZone {
		return agendaBookingConfirmation{}, ErrTimeZoneChanged
	}
	location, err := time.LoadLocation(establishment.TimeZone)
	if err != nil {
		return agendaBookingConfirmation{}, err
	}
	at := now()
	window := availability.NewBookingWindow(at, location, nil, nil)
	terms := BookingTerms{PriceCents: pair.PriceCents, DurationMinutes: pair.DurationMinutes}
	slot, free, err := checkBookingSlot(ctx, queries, tenant, professional, window, input.StartsAt, terms.DurationMinutes, pgtype.UUID{})
	if err != nil {
		return agendaBookingConfirmation{}, err
	}
	if terms != input.Expected {
		return agendaBookingConfirmation{}, TermsChangedError{Current: terms, SlotAvailable: free}
	}
	if !free {
		return agendaBookingConfirmation{}, ErrSlotUnavailable
	}
	booked, err := persistBookedAppointment(ctx, queries, tenant, professional, establishment.OperationalDataStartedAt.Valid, input, digest, slot, at)
	if err != nil {
		return agendaBookingConfirmation{}, err
	}
	if slot.StartsAt.Before(now()) {
		return agendaBookingConfirmation{}, ErrSlotUnavailable
	}
	return readAgendaBooking(ctx, queries, tenant, professional, true, booked.ID, establishment.TimeZone)
}

func readAgendaBooking(ctx context.Context, queries *db.Queries, tenant, professional pgtype.UUID, restrictProfessional bool, appointmentID pgtype.UUID, zone string) (agendaBookingConfirmation, error) {
	professional.Valid = restrictProfessional
	row, err := queries.GetAgendaBooking(ctx, db.GetAgendaBookingParams{
		EstablishmentID: tenant, ProfessionalID: professional, AppointmentID: appointmentID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return agendaBookingConfirmation{}, errAgendaAppointmentNotFound
	}
	if err != nil {
		return agendaBookingConfirmation{}, err
	}
	return agendaBookingConfirmation{
		Appointment: agendaAppointment{
			ID: row.ID.Bytes, ProfessionalID: row.ProfessionalID.Bytes, ServiceID: row.ServiceID.Bytes,
			ProfessionalName: row.ProfessionalName, ServiceName: row.ServiceName, ClientName: row.ClientName,
			StartsAt: row.StartsAt.Time.UTC(), EndsAt: row.EndsAt.Time.UTC(), State: row.State, Version: row.ScheduleVersion,
			PriceCents: row.PriceCents,
			Completion: agendaCompletionFromColumns(row.ChargedAmountCents, row.PaymentMethod, row.CommissionAmountCents, row.CompletedAt, row.VoidedAt),
		},
		TimeZone: zone, Terms: BookingTerms{PriceCents: row.PriceCents, DurationMinutes: row.DurationMinutes},
	}, nil
}
