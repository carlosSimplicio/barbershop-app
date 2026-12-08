package availability

import (
	"context"
	"errors"
	"fmt"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/establishment"
	"barbershop-app/backend/internal/professionals/schedule"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStore struct {
	pool *pgxpool.Pool
}

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

func (store *PostgresStore) readDay(ctx context.Context, query Query, requireAccess scheduleAccessCheck) (Day, error) {
	var result Day
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		result, err = readDaySnapshot(ctx, tx, query, requireAccess)
		return err
	})
	return result, err
}

func readDaySnapshot(ctx context.Context, tx pgx.Tx, query Query, requireAccess scheduleAccessCheck) (Day, error) {
	establishmentStore := establishment.NewPostgresPublicEstablishmentStore(tx)
	resolver := establishment.NewPublicEstablishmentResolver(establishmentStore)
	publicEstablishment, err := resolver.Resolve(ctx, query.Slug)
	if errors.Is(err, establishment.ErrPublicEstablishmentNotFound) {
		return Day{}, ErrNotFound
	}
	if err != nil {
		return Day{}, err
	}
	establishmentID, err := uuid.Parse(publicEstablishment.ID)
	if err != nil {
		return Day{}, fmt.Errorf("parse public establishment ID: %w", err)
	}
	ids := db.GetPublicAvailabilityPairParams{
		EstablishmentID: pgtype.UUID{Bytes: establishmentID, Valid: true},
		ProfessionalID:  pgtype.UUID{Bytes: query.ProfessionalID, Valid: true},
		ServiceID:       pgtype.UUID{Bytes: query.ServiceID, Valid: true},
	}
	queries := db.New(tx)
	pair, err := queries.GetPublicAvailabilityPair(ctx, ids)
	if errors.Is(err, pgx.ErrNoRows) {
		return Day{}, ErrNotFound
	}
	if err != nil {
		return Day{}, fmt.Errorf("get public availability pair: %w", err)
	}
	trials := entitlements.NewPostgresStore(tx)
	at, err := requireAccess(ctx, publicEstablishment.ID, trials)
	if err != nil {
		return Day{}, err
	}
	location, err := time.LoadLocation(pair.TimeZone)
	if err != nil {
		return Day{}, fmt.Errorf("load availability time zone: %w", err)
	}
	window := NewBookingWindow(at, location, optionalInt32(pair.MinimumBookingNoticeMinutes), optionalInt32(pair.BookingHorizonDays))
	slots, err := window.ListFreeSlotsOn(ctx, queries, ids.EstablishmentID, ids.ProfessionalID, query.Date, pair.DurationMinutes, pgtype.UUID{})
	return Day{TimeZone: location.String(), Slots: slots}, err
}

// ListFreeSlotsOn applies the booking window, work periods, and occupancy in the caller's snapshot.
// The caller may exclude a reservation only after authorizing a change to that reservation.
func (window BookingWindow) ListFreeSlotsOn(ctx context.Context, queries *db.Queries, establishmentID, professionalID pgtype.UUID, date time.Time, durationMinutes int32, ignoredAppointmentID pgtype.UUID) ([]Slot, error) {
	candidates := window.candidatesOn(date, durationMinutes)
	if len(candidates) == 0 {
		return nil, nil
	}
	periods, err := queries.ListPublicAvailabilityWorkPeriods(ctx, db.ListPublicAvailabilityWorkPeriodsParams{
		EstablishmentID: establishmentID, ProfessionalID: professionalID,
		Weekdays: candidateWeekdays(candidates, window.location),
	})
	if err != nil {
		return nil, fmt.Errorf("list public availability work periods: %w", err)
	}
	workPeriods := make([]schedule.Period, 0, len(periods))
	for _, period := range periods {
		workPeriods = append(workPeriods, schedule.Period(period))
	}
	workingSlots := slotsWithinWorkPeriods(candidates, workPeriods, window.location)
	if len(workingSlots) == 0 {
		return nil, nil
	}

	return filterFreeSlots(ctx, queries, establishmentID, professionalID, workingSlots, ignoredAppointmentID)
}

// FilterFreeSlots uses the caller's transaction to check the same occupancy for reads and bookings.
func FilterFreeSlots(ctx context.Context, queries *db.Queries, establishmentID, professionalID pgtype.UUID, slots []Slot) ([]Slot, error) {
	return filterFreeSlots(ctx, queries, establishmentID, professionalID, slots, pgtype.UUID{})
}

func filterFreeSlots(ctx context.Context, queries *db.Queries, establishmentID, professionalID pgtype.UUID, slots []Slot, ignoredAppointmentID pgtype.UUID) ([]Slot, error) {
	ranges := make([]pgtype.Range[pgtype.Timestamptz], len(slots))
	for index, slot := range slots {
		ranges[index] = pgtype.Range[pgtype.Timestamptz]{
			Lower:     pgtype.Timestamptz{Time: slot.StartsAt, Valid: true},
			Upper:     pgtype.Timestamptz{Time: slot.EndsAt, Valid: true},
			LowerType: pgtype.Inclusive, UpperType: pgtype.Exclusive, Valid: true,
		}
	}
	freeCandidates, err := queries.ListUnblockedPublicAvailabilityCandidates(ctx, db.ListUnblockedPublicAvailabilityCandidatesParams{
		EstablishmentID: establishmentID, ProfessionalID: professionalID,
		CandidateRanges: ranges, IgnoredAppointmentID: ignoredAppointmentID,
	})
	if err != nil {
		return nil, fmt.Errorf("filter public availability candidates by blocks and appointments: %w", err)
	}
	free := make([]Slot, 0, len(freeCandidates))
	for _, candidateNumber := range freeCandidates {
		free = append(free, slots[candidateNumber-1])
	}
	return free, nil
}

func optionalInt32(value pgtype.Int4) *int32 {
	if !value.Valid {
		return nil
	}
	return &value.Int32
}
