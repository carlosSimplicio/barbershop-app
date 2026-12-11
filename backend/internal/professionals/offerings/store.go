package offerings

import (
	"context"
	"errors"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/catalog"
	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/professionals"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool, queries: db.New(pool)}
}
func parseUUID(value string) (pgtype.UUID, error) {
	parsed, err := uuid.Parse(value)
	return pgtype.UUID{Bytes: parsed, Valid: err == nil}, err
}

func (store *PostgresStore) GetProfessional(ctx context.Context, establishmentID, professionalID string) (Professional, error) {
	establishmentUUID, err := parseUUID(establishmentID)
	if err != nil {
		return Professional{}, err
	}
	professionalUUID, err := parseUUID(professionalID)
	if err != nil {
		return Professional{}, err
	}
	row, err := store.queries.GetServicesProfessional(ctx, db.GetServicesProfessionalParams{UserID: professionalUUID, EstablishmentID: establishmentUUID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Professional{}, ErrNotFound
	}
	return Professional{ID: uuid.UUID(row.UserID.Bytes).String(), Name: row.Name, Active: row.Active}, err
}

func (store *PostgresStore) List(ctx context.Context, establishmentID, professionalID string, limit, offset int32) ([]Offering, error) {
	establishmentUUID, err := parseUUID(establishmentID)
	if err != nil {
		return nil, err
	}
	professionalUUID, err := parseUUID(professionalID)
	if err != nil {
		return nil, err
	}
	rows, err := store.queries.ListProfessionalOfferings(ctx, db.ListProfessionalOfferingsParams{EstablishmentID: establishmentUUID, ProfessionalID: professionalUUID, PageLimit: limit, PageOffset: offset})
	if err != nil {
		return nil, err
	}
	items := make([]Offering, 0, len(rows))
	for _, row := range rows {
		items = append(items, Offering{Offering: catalog.Offering{ID: uuid.UUID(row.ID.Bytes).String(), Name: row.Name, PriceCents: int64(row.PriceCents), DurationMinutes: int64(row.DurationMinutes), Active: row.Active}, Associated: row.Associated})
	}
	return items, nil
}

func (store *PostgresStore) Set(ctx context.Context, establishmentID, professionalID, offeringID string, associated bool) (Offering, error) {
	establishmentUUID, err := parseUUID(establishmentID)
	if err != nil {
		return Offering{}, err
	}
	professionalUUID, err := parseUUID(professionalID)
	if err != nil {
		return Offering{}, err
	}
	offeringUUID, err := parseUUID(offeringID)
	if err != nil {
		return Offering{}, err
	}
	transaction, err := store.pool.Begin(ctx)
	if err != nil {
		return Offering{}, err
	}
	defer transaction.Rollback(ctx)
	queries := store.queries.WithTx(transaction)
	if _, err := queries.GetServicesProfessional(ctx, db.GetServicesProfessionalParams{UserID: professionalUUID, EstablishmentID: establishmentUUID}); errors.Is(err, pgx.ErrNoRows) {
		return Offering{}, ErrNotFound
	} else if err != nil {
		return Offering{}, err
	}
	row, err := queries.GetOffering(ctx, db.GetOfferingParams{ID: offeringUUID, EstablishmentID: establishmentUUID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Offering{}, ErrNotFound
	}
	if err != nil {
		return Offering{}, err
	}
	active, err := queries.SetProfessionalOffering(ctx, db.SetProfessionalOfferingParams{EstablishmentID: establishmentUUID, ProfessionalID: professionalUUID, ServiceID: offeringUUID, Associated: associated})
	// A skipped conflict update holds the pair lock with the desired state already
	// persisted. Removing an absent pair is also a no-op, ordered before any concurrent insert.
	if errors.Is(err, pgx.ErrNoRows) {
		active = associated
		err = nil
	}
	if err != nil {
		return Offering{}, err
	}
	if err := transaction.Commit(ctx); err != nil {
		return Offering{}, err
	}
	return Offering{Offering: catalog.Offering{ID: offeringID, Name: row.Name, PriceCents: int64(row.PriceCents), DurationMinutes: int64(row.DurationMinutes), Active: row.Active}, Associated: active}, nil
}

func (store *PostgresStore) GetCommission(ctx context.Context, establishmentID, professionalID, offeringID string) (Commission, error) {
	input, err := commissionQueryParams(establishmentID, professionalID, offeringID)
	if err != nil {
		return Commission{}, err
	}
	return readCommission(ctx, store.queries, input)
}

func (store *PostgresStore) SetCommission(ctx context.Context, establishmentID, professionalID, offeringID string, rule *professionals.CommissionRule, requireWrite func(context.Context, entitlements.Store) error) (Commission, error) {
	input, err := commissionQueryParams(establishmentID, professionalID, offeringID)
	if err != nil {
		return Commission{}, err
	}
	transaction, err := store.pool.Begin(ctx)
	if err != nil {
		return Commission{}, err
	}
	defer transaction.Rollback(ctx)
	queries := store.queries.WithTx(transaction)

	// Appointment completion holds this lock from before it captures the completion time.
	if _, err := queries.LockProfessionalUser(ctx, db.LockProfessionalUserParams{ID: input.ProfessionalID, EstablishmentID: input.EstablishmentID}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Commission{}, ErrNotFound
		}
		return Commission{}, err
	}
	// The same row is locked by association transitions. PostgreSQL rechecks
	// active after a concurrent update before confirming the lock.
	if _, err := queries.LockProfessionalServiceCommission(ctx, db.LockProfessionalServiceCommissionParams(input)); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Commission{}, ErrNotFound
		}
		return Commission{}, err
	}
	if err := requireWrite(ctx, entitlements.NewPostgresStore(transaction)); err != nil {
		return Commission{}, err
	}
	rate, amount := professionals.CommissionColumns(rule)
	if err := queries.SetProfessionalServiceCommission(ctx, db.SetProfessionalServiceCommissionParams{
		EstablishmentID: input.EstablishmentID, ProfessionalID: input.ProfessionalID, ServiceID: input.ServiceID,
		CommissionRateBasisPoints: rate, CommissionAmountCents: amount,
	}); err != nil {
		return Commission{}, err
	}
	confirmed, err := readCommission(ctx, queries, input)
	if err != nil {
		return Commission{}, err
	}
	if err := transaction.Commit(ctx); err != nil {
		return Commission{}, err
	}
	return confirmed, nil
}

func commissionQueryParams(establishmentID, professionalID, offeringID string) (db.GetProfessionalServiceCommissionParams, error) {
	establishmentUUID, err := parseUUID(establishmentID)
	if err != nil {
		return db.GetProfessionalServiceCommissionParams{}, err
	}
	professionalUUID, err := parseUUID(professionalID)
	if err != nil {
		return db.GetProfessionalServiceCommissionParams{}, err
	}
	offeringUUID, err := parseUUID(offeringID)
	if err != nil {
		return db.GetProfessionalServiceCommissionParams{}, err
	}
	return db.GetProfessionalServiceCommissionParams{
		EstablishmentID: establishmentUUID, ProfessionalID: professionalUUID, ServiceID: offeringUUID,
	}, nil
}

func readCommission(ctx context.Context, queries *db.Queries, params db.GetProfessionalServiceCommissionParams) (Commission, error) {
	row, err := queries.GetProfessionalServiceCommission(ctx, params)
	if errors.Is(err, pgx.ErrNoRows) {
		return Commission{}, ErrNotFound
	}
	if err != nil {
		return Commission{}, err
	}
	// The inner join and profile constraint guarantee a populated default rule.
	return Commission{
		Commission:        professionals.CommissionRuleFromColumns(row.CommissionRateBasisPoints, row.CommissionAmountCents),
		DefaultCommission: *professionals.CommissionRuleFromColumns(row.DefaultRateBasisPoints, row.DefaultAmountCents),
	}, nil
}
