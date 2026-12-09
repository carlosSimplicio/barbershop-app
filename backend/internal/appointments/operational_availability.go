package appointments

import (
	"context"
	"errors"
	"fmt"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/availability"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	errAgendaPairNotFound        = errors.New("eligible pair not found in operational agenda")
	errAgendaAppointmentNotFound = errors.New("appointment not found in operational agenda")
)

type agendaAvailabilityQuery struct {
	Date           time.Time
	ServiceID      uuid.UUID
	ProfessionalID uuid.UUID
	Origin         *agendaAppointmentReference
}

type agendaAppointmentReference struct {
	ID      uuid.UUID
	Version int64
}

func (service *AgendaService) availability(ctx context.Context, principal auth.Principal, input agendaAvailabilityQuery) (ReschedulingAvailability, error) {
	tenant, _, err := resolveAgendaScope(principal, uuid.NullUUID{UUID: input.ProfessionalID, Valid: true})
	if err != nil {
		return ReschedulingAvailability{}, err
	}
	var originProfessional uuid.NullUUID
	if principal.Role == "professional" {
		originProfessional = uuid.NullUUID{UUID: input.ProfessionalID, Valid: true}
	}
	return service.store.readAgendaAvailability(ctx, tenant, originProfessional, input, service.now)
}

func (store *PostgresStore) readAgendaAvailability(ctx context.Context, tenant uuid.UUID, originProfessional uuid.NullUUID, input agendaAvailabilityQuery, now func() time.Time) (ReschedulingAvailability, error) {
	var result ReschedulingAvailability
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		result, err = readAgendaAvailabilitySnapshot(ctx, db.New(tx), dbUUID(tenant), originProfessional, input, now)
		return err
	})
	return result, err
}

func readAgendaAvailabilitySnapshot(ctx context.Context, queries *db.Queries, tenant pgtype.UUID, originProfessional uuid.NullUUID, input agendaAvailabilityQuery, now func() time.Time) (ReschedulingAvailability, error) {
	var origin db.GetAgendaReservationRow
	if input.Origin != nil {
		var err error
		origin, err = getAgendaReservation(ctx, queries, tenant, originProfessional, *input.Origin)
		if err != nil {
			return ReschedulingAvailability{}, err
		}
	}
	professional := dbUUID(input.ProfessionalID)
	pair, err := queries.GetPublicAvailabilityPair(ctx, db.GetPublicAvailabilityPairParams{
		EstablishmentID: tenant, ProfessionalID: professional, ServiceID: dbUUID(input.ServiceID),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ReschedulingAvailability{}, errAgendaPairNotFound
	}
	if err != nil {
		return ReschedulingAvailability{}, fmt.Errorf("read operational availability pair: %w", err)
	}
	location, err := time.LoadLocation(pair.TimeZone)
	if err != nil {
		return ReschedulingAvailability{}, fmt.Errorf("load operational availability time zone: %w", err)
	}
	terms := BookingTerms{PriceCents: pair.PriceCents, DurationMinutes: pair.DurationMinutes}
	if origin.ID.Valid {
		terms = reschedulingTerms(ReschedulingReservation{
			ServiceID: origin.ServiceID.Bytes, BookingTerms: BookingTerms{PriceCents: origin.PriceCents, DurationMinutes: origin.DurationMinutes},
		}, input.ServiceID, terms)
	}
	window := availability.NewBookingWindow(now(), location, nil, nil)
	slots, err := window.ListFreeSlotsOn(ctx, queries, tenant, professional, input.Date, terms.DurationMinutes, origin.ID)
	if err != nil {
		return ReschedulingAvailability{}, err
	}
	return ReschedulingAvailability{Day: availability.Day{TimeZone: pair.TimeZone, Slots: slots}, Terms: terms}, nil
}

func getAgendaReservation(ctx context.Context, queries *db.Queries, tenant pgtype.UUID, professional uuid.NullUUID, reference agendaAppointmentReference) (db.GetAgendaReservationRow, error) {
	row, err := queries.GetAgendaReservation(ctx, db.GetAgendaReservationParams{
		EstablishmentID: tenant, ProfessionalID: pgtype.UUID{Bytes: professional.UUID, Valid: professional.Valid},
		AppointmentID: dbUUID(reference.ID),
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return db.GetAgendaReservationRow{}, errAgendaAppointmentNotFound
	case err != nil:
		return db.GetAgendaReservationRow{}, fmt.Errorf("read operational availability origin: %w", err)
	case row.State != "scheduled" || row.ScheduleVersion != reference.Version:
		return db.GetAgendaReservationRow{}, errReschedulingVersionChanged
	default:
		return row, nil
	}
}
