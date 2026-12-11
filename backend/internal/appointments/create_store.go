package appointments

import (
	"context"
	"crypto/subtle"
	"errors"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/availability"
	"barbershop-app/backend/internal/clients"
	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/establishment"
	"barbershop-app/backend/internal/professionals/schedule"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

type lockedBookingTarget struct {
	tenant, professional pgtype.UUID
	profile              establishment.PublicEstablishment
	active               bool
	operational          bool
}

func (store *PostgresStore) createAppointment(ctx context.Context, slug string, input CreateInput, digest []byte, requireAccess scheduleAccessCheck) (Confirmation, error) {
	var confirmation Confirmation
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		var err error
		confirmation, err = createAppointmentInTransaction(ctx, tx, slug, input, digest, requireAccess)
		return err
	})
	return confirmation, err
}

func createAppointmentInTransaction(ctx context.Context, tx pgx.Tx, slug string, input CreateInput, digest []byte, requireAccess scheduleAccessCheck) (Confirmation, error) {
	queries := db.New(tx)
	resolver := establishment.NewPublicEstablishmentResolver(establishment.NewPostgresPublicEstablishmentStore(tx))
	target, err := lockBookingTarget(ctx, queries, resolver, slug, input.ProfessionalID)
	if err != nil {
		return Confirmation{}, err
	}
	tenant, professional, profile := target.tenant, target.professional, target.profile
	trials := entitlements.NewPostgresStore(tx)
	if _, err := requireAccess(ctx, profile.ID, trials); err != nil {
		return Confirmation{}, err
	}
	operationKey := dbUUID(input.OperationKey)
	existing, err := queries.GetAppointmentCreation(ctx, db.GetAppointmentCreationParams{EstablishmentID: tenant, OperationKey: operationKey})
	if err == nil {
		if subtle.ConstantTimeCompare(digest, existing.RequestDigest) != 1 {
			return Confirmation{}, ErrOperationConflict
		}
		// A replay must not report a reservation that the establishment has since canceled as confirmed.
		if existing.State != "scheduled" {
			if _, err := requireAccess(ctx, profile.ID, trials); err != nil {
				return Confirmation{}, err
			}
			return Confirmation{}, ErrNoLongerScheduled
		}
		confirmation := confirmationFromRecord(existing.ID, existing.StartsAt, existing.EndsAt, profile.TimeZone, BookingTerms{
			PriceCents: existing.PriceCents, DurationMinutes: existing.DurationMinutes,
		})
		confirmation.ServiceName, confirmation.ProfessionalName = existing.ServiceName, existing.ProfessionalName
		confirmation.Rescheduled = existing.ScheduleVersion > 0
		_, err := requireAccess(ctx, profile.ID, trials)
		return confirmation, err
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Confirmation{}, err
	}
	if !target.active {
		return Confirmation{}, ErrBookingNotFound
	}
	serviceID := dbUUID(input.ServiceID)
	pair, err := queries.LockPublicBookingPair(ctx, db.LockPublicBookingPairParams{
		EstablishmentID: tenant, ProfessionalID: professional, ServiceID: serviceID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Confirmation{}, ErrBookingNotFound
	}
	if err != nil {
		return Confirmation{}, err
	}
	at, err := requireAccess(ctx, profile.ID, trials)
	if err != nil {
		return Confirmation{}, err
	}
	if profile.TimeZone != input.TimeZone {
		return Confirmation{}, ErrTimeZoneChanged
	}
	slot, free, err := checkPublicBookingSlot(ctx, queries, tenant, professional, profile.TimeZone, input.StartsAt, at, pair, pair.DurationMinutes, pgtype.UUID{})
	if err != nil {
		return Confirmation{}, err
	}
	terms := BookingTerms{PriceCents: pair.PriceCents, DurationMinutes: pair.DurationMinutes}
	if terms != input.Expected {
		return Confirmation{}, TermsChangedError{Current: terms, SlotAvailable: free}
	}
	if !free {
		return Confirmation{}, ErrSlotUnavailable
	}
	booked, err := persistBookedAppointment(ctx, queries, tenant, professional, target.operational, input, digest, slot, at)
	if err != nil {
		return Confirmation{}, err
	}
	if _, err := requireAccess(ctx, profile.ID, trials); err != nil {
		return Confirmation{}, err
	}
	confirmation := confirmationFromRecord(booked.ID, booked.StartsAt, booked.EndsAt, profile.TimeZone, terms)
	confirmation.ServiceName, confirmation.ProfessionalName = pair.ServiceName, pair.ProfessionalName
	return confirmation, nil
}

// persistBookedAppointment records the reservation and its operation after the caller validates the terms and acquires the scheduling locks.
func persistBookedAppointment(ctx context.Context, queries *db.Queries, tenant, professional pgtype.UUID, operational bool, input CreateInput, digest []byte, slot availability.Slot, at time.Time) (db.InsertAppointmentRow, error) {
	clientID, err := clients.FindOrCreate(ctx, queries, tenant, input.Client)
	if err != nil {
		return db.InsertAppointmentRow{}, err
	}
	booked, err := queries.InsertAppointment(ctx, db.InsertAppointmentParams{
		EstablishmentID: tenant, ProfessionalID: professional, ServiceID: dbUUID(input.ServiceID), ClientID: clientID,
		StartsAt: dbTime(slot.StartsAt), EndsAt: dbTime(slot.EndsAt), PriceCents: input.Expected.PriceCents, DurationMinutes: input.Expected.DurationMinutes, CreatedAt: dbTime(at),
	})
	if err != nil {
		if isScheduledOccupationConflict(err) {
			return db.InsertAppointmentRow{}, ErrSlotUnavailable
		}
		return db.InsertAppointmentRow{}, err
	}
	if err := queries.RecordAppointmentCreation(ctx, db.RecordAppointmentCreationParams{
		EstablishmentID: tenant, OperationKey: dbUUID(input.OperationKey), AppointmentID: booked.ID, RequestDigest: digest,
	}); err != nil {
		return db.InsertAppointmentRow{}, err
	}
	if !operational {
		if err := markOperationalDataStarted(ctx, queries, tenant, at); err != nil {
			return db.InsertAppointmentRow{}, err
		}
	}
	return booked, nil
}

// markOperationalDataStarted fixes the establishment's time zone in the transaction that writes its first operational record.
func markOperationalDataStarted(ctx context.Context, queries *db.Queries, tenant pgtype.UUID, at time.Time) error {
	updated, err := queries.MarkEstablishmentOperationalDataStarted(ctx, db.MarkEstablishmentOperationalDataStartedParams{
		ID: tenant, OperationalDataStartedAt: dbTime(at),
	})
	if err != nil {
		return err
	}
	if updated != 1 {
		return errors.New("operational marker was not updated")
	}
	return nil
}

func lockBookingTarget(ctx context.Context, queries *db.Queries, resolver *establishment.PublicEstablishmentResolver, slug string, professionalID uuid.UUID) (lockedBookingTarget, error) {
	profile, err := resolver.Resolve(ctx, slug)
	if err != nil {
		return lockedBookingTarget{}, err
	}
	parsedTenant, err := uuid.Parse(profile.ID)
	if err != nil {
		return lockedBookingTarget{}, err
	}
	tenant, professional := dbUUID(parsedTenant), dbUUID(professionalID)
	// Block creation and weekly schedule changes take the same user lock before locking the establishment.
	user, err := queries.LockProfessionalUser(ctx, db.LockProfessionalUserParams{EstablishmentID: tenant, ID: professional})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return lockedBookingTarget{}, err
	}
	active := err == nil && user.Active
	lockedEstablishment, err := queries.LockEstablishmentOperationalWrite(ctx, tenant)
	if errors.Is(err, pgx.ErrNoRows) {
		return lockedBookingTarget{}, ErrBookingNotFound
	}
	if err != nil {
		return lockedBookingTarget{}, err
	}
	// A fresh read after acquiring the establishment lock verifies the current public state.
	current, err := resolver.Resolve(ctx, slug)
	if err != nil {
		return lockedBookingTarget{}, err
	}
	if current.ID != profile.ID {
		return lockedBookingTarget{}, ErrBookingNotFound
	}
	return lockedBookingTarget{tenant: tenant, professional: professional, profile: current, active: active, operational: lockedEstablishment.OperationalDataStartedAt.Valid}, nil
}

func checkPublicBookingSlot(ctx context.Context, queries *db.Queries, tenant, professional pgtype.UUID, zone string, start, now time.Time, pair db.LockPublicBookingPairRow, durationMinutes int32, ignoredAppointmentID pgtype.UUID) (availability.Slot, bool, error) {
	location, err := time.LoadLocation(zone)
	if err != nil {
		return availability.Slot{}, false, err
	}
	window := availability.NewBookingWindow(now, location, optionalInt32(pair.MinimumBookingNoticeMinutes), optionalInt32(pair.BookingHorizonDays))
	return checkBookingSlot(ctx, queries, tenant, professional, window, start, durationMinutes, ignoredAppointmentID)
}

func checkBookingSlot(ctx context.Context, queries *db.Queries, tenant, professional pgtype.UUID, window availability.BookingWindow, start time.Time, durationMinutes int32, ignoredAppointmentID pgtype.UUID) (availability.Slot, bool, error) {
	rows, err := queries.ListProfessionalWorkPeriods(ctx, db.ListProfessionalWorkPeriodsParams{EstablishmentID: tenant, ProfessionalID: professional})
	if err != nil {
		return availability.Slot{}, false, err
	}
	periods := make([]schedule.Period, 0, len(rows))
	for _, row := range rows {
		periods = append(periods, schedule.Period(row))
	}
	slot, covered := window.SlotAt(start, durationMinutes, periods)
	if !covered {
		return availability.Slot{}, false, nil
	}
	free, err := availability.FilterFreeSlots(ctx, queries, tenant, professional, []availability.Slot{slot}, ignoredAppointmentID)
	return slot, len(free) == 1, err
}

func confirmationFromRecord(id pgtype.UUID, start, end pgtype.Timestamptz, zone string, terms BookingTerms) Confirmation {
	return Confirmation{ID: id.Bytes, StartsAt: start.Time.UTC(), EndsAt: end.Time.UTC(), TimeZone: zone, Terms: terms}
}

func dbUUID(id uuid.UUID) pgtype.UUID { return pgtype.UUID{Bytes: id, Valid: true} }

func isScheduledOccupationConflict(err error) bool {
	var postgresError *pgconn.PgError
	return errors.As(err, &postgresError) && postgresError.ConstraintName == "appointments_scheduled_occupation"
}

func dbTime(instant time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: instant, Valid: true}
}

func optionalInt32(value pgtype.Int4) *int32 {
	if !value.Valid {
		return nil
	}
	return &value.Int32
}
