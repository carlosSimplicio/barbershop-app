package availability

import (
	"context"
	"errors"
	"fmt"
	"slices"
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

func (store *PostgresStore) readDay(ctx context.Context, query Query, at time.Time, requireAccess scheduleAccessCheck) (dayData, error) {
	var result dayData
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		result, err = readDaySnapshot(ctx, tx, query, at, requireAccess)
		return err
	})
	return result, err
}

func readDaySnapshot(ctx context.Context, tx pgx.Tx, query Query, at time.Time, requireAccess scheduleAccessCheck) (dayData, error) {
	establishmentStore := establishment.NewPostgresPublicEstablishmentStore(tx)
	resolver := establishment.NewPublicEstablishmentResolver(establishmentStore)
	publicEstablishment, err := resolver.Resolve(ctx, query.Slug)
	if errors.Is(err, establishment.ErrPublicEstablishmentNotFound) {
		return dayData{}, ErrNotFound
	}
	if err != nil {
		return dayData{}, err
	}
	establishmentID, err := uuid.Parse(publicEstablishment.ID)
	if err != nil {
		return dayData{}, fmt.Errorf("parse public establishment ID: %w", err)
	}
	ids := db.GetPublicAvailabilityPairParams{
		EstablishmentID: pgtype.UUID{Bytes: establishmentID, Valid: true},
		ProfessionalID:  pgtype.UUID{Bytes: query.ProfessionalID, Valid: true},
		ServiceID:       pgtype.UUID{Bytes: query.ServiceID, Valid: true},
	}
	queries := db.New(tx)
	pair, err := queries.GetPublicAvailabilityPair(ctx, ids)
	if errors.Is(err, pgx.ErrNoRows) {
		return dayData{}, ErrNotFound
	}
	if err != nil {
		return dayData{}, fmt.Errorf("get public availability pair: %w", err)
	}
	trials := entitlements.NewPostgresStore(tx)
	if err := requireAccess(ctx, publicEstablishment.ID, trials); err != nil {
		return dayData{}, err
	}
	location, err := time.LoadLocation(pair.TimeZone)
	if err != nil {
		return dayData{}, fmt.Errorf("load availability time zone: %w", err)
	}
	window := newBookingWindow(at, location, optionalInt32(pair.MinimumBookingNoticeMinutes), optionalInt32(pair.BookingHorizonDays))
	candidates := slices.DeleteFunc(candidateSlots(query.Date, location, pair.DurationMinutes), func(slot Slot) bool {
		return !window.allows(slot.StartsAt) || !fitsRFC3339(slot.StartsAt) || !fitsRFC3339(slot.EndsAt)
	})
	result := dayData{location: location, candidates: candidates}
	if len(candidates) == 0 {
		return result, nil
	}
	periods, err := queries.ListPublicAvailabilityWorkPeriods(ctx, db.ListPublicAvailabilityWorkPeriodsParams{
		EstablishmentID: ids.EstablishmentID, ProfessionalID: ids.ProfessionalID,
		Weekdays: candidateWeekdays(candidates, location),
	})
	if err != nil {
		return dayData{}, fmt.Errorf("list public availability work periods: %w", err)
	}
	if len(periods) == 0 {
		return result, nil
	}
	result.periods = make([]schedule.Period, 0, len(periods))
	for _, period := range periods {
		result.periods = append(result.periods, schedule.Period(period))
	}
	blocks, err := queries.ListPublicAvailabilityBlocks(ctx, db.ListPublicAvailabilityBlocksParams{
		EstablishmentID: ids.EstablishmentID, ProfessionalID: ids.ProfessionalID,
		WindowStart: pgtype.Timestamptz{Time: candidates[0].StartsAt, Valid: true},
		WindowEnd:   pgtype.Timestamptz{Time: candidates[len(candidates)-1].EndsAt, Valid: true},
	})
	if err != nil {
		return dayData{}, fmt.Errorf("list public availability blocks: %w", err)
	}
	result.blocks = make([]Slot, 0, len(blocks))
	for _, block := range blocks {
		result.blocks = append(result.blocks, Slot{StartsAt: block.StartsAt.Time, EndsAt: block.EndsAt.Time})
	}
	return result, nil
}

func optionalInt32(value pgtype.Int4) *int32 {
	if !value.Valid {
		return nil
	}
	return &value.Int32
}
