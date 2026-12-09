package appointments

import (
	"context"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/establishment"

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

func (store *PostgresStore) readOptions(ctx context.Context, slug string, requireAccess scheduleAccessCheck) (BookingOptions, error) {
	var result BookingOptions
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		result, err = readOptionsSnapshot(ctx, tx, slug, requireAccess)
		return err
	})
	return result, err
}

func readOptionsSnapshot(ctx context.Context, tx pgx.Tx, slug string, requireAccess scheduleAccessCheck) (BookingOptions, error) {
	resolver := establishment.NewPublicEstablishmentResolver(establishment.NewPostgresPublicEstablishmentStore(tx))
	profile, err := resolver.Resolve(ctx, slug)
	if err != nil {
		return BookingOptions{}, err
	}
	if _, err := requireAccess(ctx, profile.ID, entitlements.NewPostgresStore(tx)); err != nil {
		return BookingOptions{}, err
	}
	tenant, err := uuid.Parse(profile.ID)
	if err != nil {
		return BookingOptions{}, err
	}
	return readBookableCatalog(ctx, db.New(tx), dbUUID(tenant), pgtype.UUID{}, profile.TimeZone)
}

func (store *PostgresStore) readAgendaOptions(ctx context.Context, tenant uuid.UUID, professional uuid.NullUUID) (BookingOptions, error) {
	var result BookingOptions
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		queries := db.New(tx)
		tenantID := dbUUID(tenant)
		zone, err := queries.GetOperationalAgendaTimeZone(ctx, tenantID)
		if err != nil {
			return err
		}
		result, err = readBookableCatalog(ctx, queries, tenantID, pgtype.UUID{Bytes: professional.UUID, Valid: professional.Valid}, zone)
		return err
	})
	return result, err
}

func readBookableCatalog(ctx context.Context, queries *db.Queries, tenant, professional pgtype.UUID, timeZone string) (BookingOptions, error) {
	pairs, err := queries.ListActiveBookingPairs(ctx, db.ListActiveBookingPairsParams{
		EstablishmentID: tenant,
		ProfessionalID:  professional,
	})
	if err != nil {
		return BookingOptions{}, err
	}
	options := BookingOptions{TimeZone: timeZone, Services: make([]BookableService, 0)}
	for _, pair := range pairs {
		id := uuid.UUID(pair.ServiceID.Bytes)
		last := len(options.Services) - 1
		if last < 0 || options.Services[last].ID != id {
			options.Services = append(options.Services, BookableService{
				ID: id, Name: pair.ServiceName, PriceCents: pair.PriceCents, DurationMinutes: pair.DurationMinutes,
			})
			last++
		}
		service := &options.Services[last]
		service.Professionals = append(service.Professionals, BookableProfessional{ID: pair.ProfessionalID.Bytes, Name: pair.ProfessionalName})
	}
	return options, nil
}
