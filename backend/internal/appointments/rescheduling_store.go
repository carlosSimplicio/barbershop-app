package appointments

import (
	"context"
	"errors"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/availability"
	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/establishment"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type reschedulingBaseline struct {
	Tenant      pgtype.UUID
	TimeZone    string
	At          time.Time
	Reservation db.GetPublicReschedulingReservationRow
}

func (store *PostgresStore) readReschedulingOptions(ctx context.Context, slug string, input ReschedulingReservationInput, requireAccess scheduleAccessCheck) (ReschedulingOptions, error) {
	var result ReschedulingOptions
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		baseline, err := readReschedulingBaseline(ctx, tx, slug, input, requireAccess)
		if err != nil {
			return err
		}
		catalog, err := readBookableCatalog(ctx, db.New(tx), baseline.Tenant, pgtype.UUID{}, baseline.TimeZone)
		if err != nil {
			return err
		}
		result = ReschedulingOptions{Reservation: reschedulingReservationFromRow(baseline.Reservation), Catalog: catalog}
		return nil
	})
	return result, err
}

func (store *PostgresStore) readReschedulingAvailability(ctx context.Context, slug string, input ReschedulingAvailabilityInput, requireAccess scheduleAccessCheck) (ReschedulingAvailability, error) {
	var result ReschedulingAvailability
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		result, err = readReschedulingAvailabilitySnapshot(ctx, tx, slug, input, requireAccess)
		return err
	})
	return result, err
}

func readReschedulingAvailabilitySnapshot(ctx context.Context, tx pgx.Tx, slug string, input ReschedulingAvailabilityInput, requireAccess scheduleAccessCheck) (ReschedulingAvailability, error) {
	baseline, err := readReschedulingBaseline(ctx, tx, slug, input.ReschedulingReservationInput, requireAccess)
	if err != nil {
		return ReschedulingAvailability{}, err
	}
	if input.Version != baseline.Reservation.ScheduleVersion {
		return ReschedulingAvailability{}, errReschedulingVersionChanged
	}
	queries := db.New(tx)
	professional := dbUUID(input.ProfessionalID)
	pair, err := queries.GetPublicAvailabilityPair(ctx, db.GetPublicAvailabilityPairParams{
		EstablishmentID: baseline.Tenant, ProfessionalID: professional, ServiceID: dbUUID(input.ServiceID),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ReschedulingAvailability{}, errReschedulingNotFound
	}
	if err != nil {
		return ReschedulingAvailability{}, err
	}
	location, err := time.LoadLocation(baseline.TimeZone)
	if err != nil {
		return ReschedulingAvailability{}, err
	}
	terms := reschedulingTerms(reschedulingReservationFromRow(baseline.Reservation), input.ServiceID, BookingTerms{
		PriceCents: pair.PriceCents, DurationMinutes: pair.DurationMinutes,
	})
	window := availability.NewBookingWindow(baseline.At, location, optionalInt32(pair.MinimumBookingNoticeMinutes), optionalInt32(pair.BookingHorizonDays))
	slots, err := window.ListFreeSlotsOn(ctx, queries, baseline.Tenant, professional, input.Date, terms.DurationMinutes, baseline.Reservation.ID)
	if err != nil {
		return ReschedulingAvailability{}, err
	}
	return ReschedulingAvailability{Day: availability.Day{TimeZone: baseline.TimeZone, Slots: slots}, Terms: terms}, nil
}

func readReschedulingBaseline(ctx context.Context, tx pgx.Tx, slug string, input ReschedulingReservationInput, requireAccess scheduleAccessCheck) (reschedulingBaseline, error) {
	resolver := establishment.NewPublicEstablishmentResolver(establishment.NewPostgresPublicEstablishmentStore(tx))
	profile, err := resolver.Resolve(ctx, slug)
	if err != nil {
		return reschedulingBaseline{}, err
	}
	decisionAt, err := requireAccess(ctx, profile.ID, entitlements.NewPostgresStore(tx))
	if err != nil {
		return reschedulingBaseline{}, err
	}
	tenant, err := uuid.Parse(profile.ID)
	if err != nil {
		return reschedulingBaseline{}, err
	}
	reservation, err := loadReschedulingReservation(ctx, db.New(tx), dbUUID(tenant), input)
	if err != nil {
		return reschedulingBaseline{}, err
	}
	if err := checkReschedulingWindow(reservation.State, reservation.StartsAt.Time, decisionAt, reservation.CustomerChangeDeadlineMinutes.Int32); err != nil {
		return reschedulingBaseline{}, err
	}
	return reschedulingBaseline{Tenant: dbUUID(tenant), TimeZone: profile.TimeZone, At: decisionAt, Reservation: reservation}, nil
}

func loadReschedulingReservation(ctx context.Context, queries *db.Queries, tenant pgtype.UUID, input ReschedulingReservationInput) (db.GetPublicReschedulingReservationRow, error) {
	reservation, err := queries.GetPublicReschedulingReservation(ctx, db.GetPublicReschedulingReservationParams{
		EstablishmentID: tenant, AppointmentID: dbUUID(input.AppointmentID), NormalizedPhone: input.NormalizedPhone,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.GetPublicReschedulingReservationRow{}, errReschedulingNotFound
	}
	return reservation, err
}

func reschedulingReservationFromRow(row db.GetPublicReschedulingReservationRow) ReschedulingReservation {
	return ReschedulingReservation{
		ID: row.ID.Bytes, Version: row.ScheduleVersion, ServiceID: row.ServiceID.Bytes, ServiceName: row.ServiceName,
		ProfessionalID: row.ProfessionalID.Bytes, ProfessionalName: row.ProfessionalName,
		StartsAt: row.StartsAt.Time.UTC(), EndsAt: row.EndsAt.Time.UTC(),
		BookingTerms: BookingTerms{PriceCents: row.PriceCents, DurationMinutes: row.DurationMinutes},
	}
}
