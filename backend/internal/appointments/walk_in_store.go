package appointments

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/clients"
	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/professionals"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (store *PostgresStore) createWalkIn(ctx context.Context, scope agendaBookingScope, input walkInInput, digest []byte, now func() time.Time, requireWrite agendaWriteCheck) (walkInConfirmation, error) {
	var result walkInConfirmation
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
		operation, err := queries.GetWalkInCreation(ctx, db.GetWalkInCreationParams{
			EstablishmentID: tenant, OperationKey: dbUUID(input.OperationKey),
		})
		record := operation.ServiceRecordID
		switch {
		case err == nil:
			if subtle.ConstantTimeCompare(digest, operation.RequestDigest) != 1 {
				return ErrOperationConflict
			}
		case !errors.Is(err, pgx.ErrNoRows):
			return fmt.Errorf("read walk-in creation: %w", err)
		case !account.Active:
			return ErrBookingNotFound
		default:
			if record, err = persistWalkIn(ctx, queries, tenant, establishment, scope, input, digest, now); err != nil {
				return err
			}
		}
		if err := requireWrite(ctx, scope.Tenant.String(), accessStore); err != nil {
			return err
		}
		result, err = readWalkIn(ctx, queries, tenant, pgtype.UUID{Bytes: professional.Bytes, Valid: scope.RestrictProfessional}, record, establishment.TimeZone)
		return err
	})
	return result, err
}

func persistWalkIn(ctx context.Context, queries *db.Queries, tenant pgtype.UUID, establishment db.LockEstablishmentOperationalWriteRow, scope agendaBookingScope, input walkInInput, digest []byte, now func() time.Time) (pgtype.UUID, error) {
	professional, service := dbUUID(input.ProfessionalID), dbUUID(input.ServiceID)
	pair, err := queries.LockPublicBookingPair(ctx, db.LockPublicBookingPairParams{
		EstablishmentID: tenant, ProfessionalID: professional, ServiceID: service,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return pgtype.UUID{}, ErrBookingNotFound
	}
	if err != nil {
		return pgtype.UUID{}, fmt.Errorf("lock walk-in offering: %w", err)
	}
	if input.TimeZone != establishment.TimeZone {
		return pgtype.UUID{}, ErrTimeZoneChanged
	}
	location, err := time.LoadLocation(establishment.TimeZone)
	if err != nil {
		return pgtype.UUID{}, err
	}
	at := now()
	if err := validateWalkInOccurrence(input.OccurredAt, at, location, scope.RestrictProfessional); err != nil {
		return pgtype.UUID{}, err
	}
	if pair.PriceCents != input.ExpectedPriceCents {
		return pgtype.UUID{}, walkInPriceChangedError{CurrentPriceCents: pair.PriceCents}
	}
	rule, err := commissionInForce(ctx, queries, tenant, professional, service)
	if err != nil {
		return pgtype.UUID{}, err
	}
	var client pgtype.UUID
	if input.Client != nil {
		if client, err = clients.FindOrCreate(ctx, queries, tenant, *input.Client); err != nil {
			return pgtype.UUID{}, fmt.Errorf("identify walk-in client: %w", err)
		}
	}
	charged := chargedAmount(input.ChargedAmountCents, pair.PriceCents)
	rate, amount := professionals.CommissionColumns(rule)
	record, err := queries.InsertWalkIn(ctx, db.InsertWalkInParams{
		EstablishmentID: tenant, ProfessionalID: professional, ServiceID: service, ClientID: client,
		ServicePriceCents:  pgtype.Int4{Int32: pair.PriceCents, Valid: true},
		ChargedAmountCents: charged, PaymentMethod: pgtype.Text{String: input.PaymentMethod, Valid: input.PaymentMethod != ""},
		CommissionRateBasisPoints: rate, CommissionRuleAmountCents: amount, CommissionAmountCents: rule.CommissionFor(charged),
		OccurredAt: dbTime(input.OccurredAt), RegisteredBy: dbUUID(scope.Actor), RegisteredAt: dbTime(at),
	})
	if err != nil {
		return pgtype.UUID{}, fmt.Errorf("insert walk-in: %w", err)
	}
	if err := queries.RecordWalkInCreation(ctx, db.RecordWalkInCreationParams{
		EstablishmentID: tenant, OperationKey: dbUUID(input.OperationKey), ServiceRecordID: record, RequestDigest: digest,
	}); err != nil {
		return pgtype.UUID{}, fmt.Errorf("record walk-in creation: %w", err)
	}
	if !establishment.OperationalDataStartedAt.Valid {
		if err := markOperationalDataStarted(ctx, queries, tenant, at); err != nil {
			return pgtype.UUID{}, err
		}
	}
	return record, nil
}

// readWalkIn limits the result to professional when it is valid.
func readWalkIn(ctx context.Context, queries *db.Queries, tenant, professional, record pgtype.UUID, zone string) (walkInConfirmation, error) {
	row, err := queries.GetWalkIn(ctx, db.GetWalkInParams{EstablishmentID: tenant, WalkInID: record, ProfessionalID: professional})
	if errors.Is(err, pgx.ErrNoRows) {
		return walkInConfirmation{}, errWalkInNotFound
	}
	if err != nil {
		return walkInConfirmation{}, fmt.Errorf("read walk-in: %w", err)
	}
	return walkInConfirmation{TimeZone: zone, WalkIn: walkIn{
		ID: row.ID.Bytes, ProfessionalID: row.ProfessionalID.Bytes, ServiceID: row.ServiceID.Bytes,
		ProfessionalName: row.ProfessionalName, ServiceName: row.ServiceName, ClientName: row.ClientName.String,
		OccurredAt: row.OccurredAt.Time.UTC(), RegisteredAt: row.RegisteredAt.Time.UTC(),
		Version: row.WalkInVersion.Int64, PriceCents: row.ServicePriceCents.Int32,
		Completion: *agendaCompletionFromColumns(pgtype.Int4{Int32: row.ChargedAmountCents, Valid: true}, row.PaymentMethod,
			pgtype.Int4{Int32: row.CommissionAmountCents, Valid: true}, row.CompletedAt, row.VoidedAt),
	}}, nil
}
