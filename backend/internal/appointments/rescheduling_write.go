package appointments

import (
	"bytes"
	"context"
	"crypto/subtle"
	"errors"
	"slices"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/availability"
	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/establishment"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

const reschedulingRevisionKeyConstraint = "appointment_reschedule_revisions_pkey"

type lockedReschedulingTarget struct {
	tenant               pgtype.UUID
	profile              establishment.PublicEstablishment
	reservation          db.GetPublicReschedulingReservationRow
	previousProfessional pgtype.UUID
	destinationActive    bool
}

func (store *PostgresStore) rescheduleAppointment(ctx context.Context, slug string, input ReschedulingInput, digest []byte, requireAccess scheduleAccessCheck) (ReschedulingConfirmation, error) {
	var result ReschedulingConfirmation
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		var err error
		result, err = rescheduleInTransaction(ctx, tx, slug, input, digest, requireAccess)
		return err
	})
	return result, err
}

func rescheduleInTransaction(ctx context.Context, tx pgx.Tx, slug string, input ReschedulingInput, digest []byte, requireAccess scheduleAccessCheck) (ReschedulingConfirmation, error) {
	queries := db.New(tx)
	trials := entitlements.NewPostgresStore(tx)
	target, err := lockPublicReschedulingTarget(ctx, tx, queries, slug, input, requireAccess)
	if err != nil {
		return ReschedulingConfirmation{}, err
	}
	if _, err := requireAccess(ctx, target.profile.ID, trials); err != nil {
		return ReschedulingConfirmation{}, err
	}
	current := target.reservation
	operation, err := queries.GetAppointmentReschedulingOperation(ctx, db.GetAppointmentReschedulingOperationParams{
		EstablishmentID: target.tenant, OperationKey: dbUUID(input.OperationKey),
	})
	if err == nil {
		if operation.ChangedBy.Valid || operation.AppointmentID != current.ID || operation.ClientID != current.ClientID ||
			subtle.ConstantTimeCompare(digest, operation.RequestDigest) != 1 {
			return ReschedulingConfirmation{}, ErrOperationConflict
		}
		if current.State != "scheduled" || operation.NewVersion != current.ScheduleVersion {
			return ReschedulingConfirmation{}, errReschedulingVersionChanged
		}
		// The client renders the confirmation in the zone it sent; a replay after a
		// zone change must ask it to reload instead of returning unrenderable data.
		if input.TimeZone != target.profile.TimeZone {
			return ReschedulingConfirmation{}, ErrTimeZoneChanged
		}
		if _, err := requireAccess(ctx, target.profile.ID, trials); err != nil {
			return ReschedulingConfirmation{}, err
		}
		return ReschedulingConfirmation{Reservation: reschedulingReservationFromRow(current), TimeZone: target.profile.TimeZone}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return ReschedulingConfirmation{}, err
	}
	if current.ScheduleVersion != input.Version || current.ProfessionalID != target.previousProfessional {
		return ReschedulingConfirmation{}, errReschedulingVersionChanged
	}
	if !target.destinationActive {
		return ReschedulingConfirmation{}, errReschedulingNotFound
	}
	professional, service := dbUUID(input.ProfessionalID), dbUUID(input.ServiceID)
	pair, err := queries.LockPublicBookingPair(ctx, db.LockPublicBookingPairParams{
		EstablishmentID: target.tenant, ProfessionalID: professional, ServiceID: service,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ReschedulingConfirmation{}, errReschedulingNotFound
	}
	if err != nil {
		return ReschedulingConfirmation{}, err
	}
	at, err := requireAccess(ctx, target.profile.ID, trials)
	if err != nil {
		return ReschedulingConfirmation{}, err
	}
	if err := checkReschedulingWindow(current.State, current.StartsAt.Time, at, current.CustomerChangeDeadlineMinutes.Int32); err != nil {
		return ReschedulingConfirmation{}, err
	}
	if input.TimeZone != target.profile.TimeZone {
		return ReschedulingConfirmation{}, ErrTimeZoneChanged
	}
	terms := reschedulingTerms(reschedulingReservationFromRow(current), input.ServiceID, BookingTerms{
		PriceCents: pair.PriceCents, DurationMinutes: pair.DurationMinutes,
	})
	slot, free, err := checkPublicBookingSlot(ctx, queries, target.tenant, professional, target.profile.TimeZone,
		input.StartsAt, at, pair, terms.DurationMinutes, current.ID)
	if err != nil {
		return ReschedulingConfirmation{}, err
	}
	if terms != input.Expected {
		return ReschedulingConfirmation{}, TermsChangedError{Current: terms, SlotAvailable: free}
	}
	if !free {
		return ReschedulingConfirmation{}, ErrSlotUnavailable
	}
	if current.ServiceID == service && current.ProfessionalID == professional && current.StartsAt.Time.Equal(slot.StartsAt) {
		return ReschedulingConfirmation{}, errReschedulingUnchanged
	}
	version, err := writeReschedulingRevision(ctx, queries, target.tenant, reschedulingReservationFromRow(current), current.ClientID, pgtype.UUID{}, input, terms, slot, at, digest)
	if err != nil {
		return ReschedulingConfirmation{}, err
	}
	finalAt, err := requireAccess(ctx, target.profile.ID, trials)
	if err != nil {
		return ReschedulingConfirmation{}, err
	}
	// The occupancy check and writes can wait after the locks used for the first decision.
	if err := checkReschedulingWindow(current.State, current.StartsAt.Time, finalAt, current.CustomerChangeDeadlineMinutes.Int32); err != nil {
		return ReschedulingConfirmation{}, err
	}
	location, err := time.LoadLocation(target.profile.TimeZone)
	if err != nil {
		return ReschedulingConfirmation{}, err
	}
	window := availability.NewBookingWindow(finalAt, location, optionalInt32(pair.MinimumBookingNoticeMinutes), optionalInt32(pair.BookingHorizonDays))
	if !window.AllowsStart(slot.StartsAt) {
		return ReschedulingConfirmation{}, ErrSlotUnavailable
	}
	current.ServiceID, current.ServiceName = service, pair.ServiceName
	current.ProfessionalID, current.ProfessionalName = professional, pair.ProfessionalName
	current.StartsAt, current.EndsAt = dbTime(slot.StartsAt), dbTime(slot.EndsAt)
	current.PriceCents, current.DurationMinutes = terms.PriceCents, terms.DurationMinutes
	current.ScheduleVersion = version
	return ReschedulingConfirmation{Reservation: reschedulingReservationFromRow(current), TimeZone: target.profile.TimeZone}, nil
}

func lockPublicReschedulingTarget(ctx context.Context, tx pgx.Tx, queries *db.Queries, slug string, input ReschedulingInput, requireAccess scheduleAccessCheck) (lockedReschedulingTarget, error) {
	resolver := establishment.NewPublicEstablishmentResolver(establishment.NewPostgresPublicEstablishmentStore(tx))
	profile, err := resolver.Resolve(ctx, slug)
	if err != nil {
		return lockedReschedulingTarget{}, err
	}
	if _, err := requireAccess(ctx, profile.ID, entitlements.NewPostgresStore(tx)); err != nil {
		return lockedReschedulingTarget{}, err
	}
	tenantID, err := uuid.Parse(profile.ID)
	if err != nil {
		return lockedReschedulingTarget{}, err
	}
	tenant := dbUUID(tenantID)
	before, err := loadReschedulingReservation(ctx, queries, tenant, input.ReschedulingReservationInput)
	if err != nil {
		return lockedReschedulingTarget{}, err
	}
	destination, err := lockReschedulingProfessionals(ctx, queries, tenant, before.ProfessionalID.Bytes, input.ProfessionalID)
	if err != nil {
		return lockedReschedulingTarget{}, err
	}
	if _, err := queries.LockEstablishmentOperationalWrite(ctx, tenant); errors.Is(err, pgx.ErrNoRows) {
		return lockedReschedulingTarget{}, errReschedulingNotFound
	} else if err != nil {
		return lockedReschedulingTarget{}, err
	}
	currentProfile, err := resolver.Resolve(ctx, slug)
	if err != nil {
		return lockedReschedulingTarget{}, err
	}
	if currentProfile.ID != profile.ID {
		return lockedReschedulingTarget{}, errReschedulingNotFound
	}
	_, err = queries.LockPublicReschedulingReservation(ctx, db.LockPublicReschedulingReservationParams{
		EstablishmentID: tenant, AppointmentID: dbUUID(input.AppointmentID), NormalizedPhone: input.NormalizedPhone,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return lockedReschedulingTarget{}, errReschedulingNotFound
	}
	if err != nil {
		return lockedReschedulingTarget{}, err
	}
	current, err := loadReschedulingReservation(ctx, queries, tenant, input.ReschedulingReservationInput)
	if err != nil {
		return lockedReschedulingTarget{}, err
	}
	return lockedReschedulingTarget{
		tenant: tenant, profile: currentProfile, reservation: current, previousProfessional: before.ProfessionalID, destinationActive: destination.Active,
	}, nil
}

func lockReschedulingProfessionals(ctx context.Context, queries *db.Queries, tenant pgtype.UUID, original, destination uuid.UUID) (db.LockProfessionalUserRow, error) {
	professionals := []uuid.UUID{original}
	if destination != original {
		professionals = append(professionals, destination)
		// Crossed swaps take the same user locks in the same order before the establishment.
		slices.SortFunc(professionals, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	}
	var destinationAccount db.LockProfessionalUserRow
	for _, professional := range professionals {
		user, err := queries.LockProfessionalUser(ctx, db.LockProfessionalUserParams{EstablishmentID: tenant, ID: dbUUID(professional)})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return db.LockProfessionalUserRow{}, err
		}
		if professional == destination && err == nil {
			destinationAccount = user
		}
	}
	return destinationAccount, nil
}

func writeReschedulingRevision(ctx context.Context, queries *db.Queries, tenant pgtype.UUID, previous ReschedulingReservation, clientID, changedBy pgtype.UUID, input ReschedulingInput, terms BookingTerms, slot availability.Slot, at time.Time, digest []byte) (int64, error) {
	service, professional := dbUUID(input.ServiceID), dbUUID(input.ProfessionalID)
	start, end := dbTime(slot.StartsAt), dbTime(slot.EndsAt)
	version, err := queries.RescheduleAppointment(ctx, db.RescheduleAppointmentParams{
		EstablishmentID: tenant, AppointmentID: dbUUID(previous.ID), ClientID: clientID, PreviousVersion: previous.Version,
		ServiceID: service, ProfessionalID: professional, StartsAt: start, EndsAt: end,
		PriceCents: terms.PriceCents, DurationMinutes: terms.DurationMinutes,
	})
	var postgresError *pgconn.PgError
	if errors.As(err, &postgresError) && postgresError.ConstraintName == "appointments_scheduled_occupation" {
		return 0, ErrSlotUnavailable
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, errReschedulingVersionChanged
	}
	if err != nil {
		return 0, err
	}
	err = queries.RecordAppointmentReschedule(ctx, db.RecordAppointmentRescheduleParams{
		EstablishmentID: tenant, AppointmentID: dbUUID(previous.ID), ClientID: clientID, ChangedAt: dbTime(at), ChangedBy: changedBy,
		OperationKey: dbUUID(input.OperationKey), RequestDigest: digest, PreviousVersion: previous.Version, NewVersion: version,
		PreviousStartsAt: dbTime(previous.StartsAt), PreviousEndsAt: dbTime(previous.EndsAt),
		PreviousServiceID: dbUUID(previous.ServiceID), PreviousProfessionalID: dbUUID(previous.ProfessionalID),
		PreviousPriceCents: previous.PriceCents, PreviousDurationMinutes: previous.DurationMinutes,
		NewStartsAt: start, NewEndsAt: end, NewServiceID: service, NewProfessionalID: professional,
		NewPriceCents: terms.PriceCents, NewDurationMinutes: terms.DurationMinutes,
	})
	// Requests for different appointments lock different rows, so a concurrent
	// reuse of the same key is only detected by the revision primary key.
	if errors.As(err, &postgresError) && postgresError.ConstraintName == reschedulingRevisionKeyConstraint {
		return 0, ErrOperationConflict
	}
	return version, err
}
