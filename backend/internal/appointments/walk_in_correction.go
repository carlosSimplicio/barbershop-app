package appointments

import (
	"context"
	"errors"
	"fmt"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/professionals"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (service *AgendaService) correctWalkIn(ctx context.Context, principal auth.Principal, input agendaCompletionCorrection) (walkInConfirmation, error) {
	scope, err := receiptCorrectionScope(principal, input)
	if err != nil {
		return walkInConfirmation{}, err
	}
	return service.store.correctWalkIn(ctx, scope, input, service.now, service.access.RequireWriteWithStore)
}

func (service *AgendaService) voidWalkIn(ctx context.Context, principal auth.Principal, input agendaCompletionVoid) (walkInConfirmation, error) {
	scope, err := ownerWriteScope(principal)
	if err != nil {
		return walkInConfirmation{}, err
	}
	return service.store.voidWalkIn(ctx, scope, input, service.now, service.access.RequireWriteWithStore)
}

func (store *PostgresStore) correctWalkIn(ctx context.Context, scope agendaBookingScope, input agendaCompletionCorrection, now func() time.Time, requireWrite agendaWriteCheck) (walkInConfirmation, error) {
	return store.changeWalkIn(ctx, scope, input.Reference.ID, requireWrite, func(queries *db.Queries, tenant, actor pgtype.UUID, record db.LockWalkInRow) error {
		return applyWalkInCorrection(ctx, queries, tenant, actor, record, input, now)
	})
}

func (store *PostgresStore) voidWalkIn(ctx context.Context, scope agendaBookingScope, input agendaCompletionVoid, now func() time.Time, requireWrite agendaWriteCheck) (walkInConfirmation, error) {
	return store.changeWalkIn(ctx, scope, input.Reference.ID, requireWrite, func(queries *db.Queries, tenant, actor pgtype.UUID, record db.LockWalkInRow) error {
		return applyWalkInVoid(ctx, queries, tenant, actor, record, input, now)
	})
}

// changeWalkIn runs apply under the agenda lock order and rechecks write access before committing.
func (store *PostgresStore) changeWalkIn(ctx context.Context, scope agendaBookingScope, id uuid.UUID, requireWrite agendaWriteCheck, apply func(*db.Queries, pgtype.UUID, pgtype.UUID, db.LockWalkInRow) error) (walkInConfirmation, error) {
	var result walkInConfirmation
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		queries := db.New(tx)
		accessStore := entitlements.NewPostgresStore(tx)
		tenant, actor, recordID := dbUUID(scope.Tenant), dbUUID(scope.Actor), dbUUID(id)
		// The professional of a walk-in never changes, so it can be read before taking the locks.
		before, err := readWalkIn(ctx, queries, tenant, pgtype.UUID{}, recordID, "")
		if err != nil {
			return err
		}
		_, establishment, err := lockAgendaWriteScope(ctx, queries, scope, tenant, dbUUID(before.WalkIn.ProfessionalID))
		if err != nil {
			return err
		}
		if err := requireWrite(ctx, scope.Tenant.String(), accessStore); err != nil {
			return err
		}
		record, err := queries.LockWalkIn(ctx, db.LockWalkInParams{EstablishmentID: tenant, WalkInID: recordID})
		if err != nil {
			return fmt.Errorf("lock walk-in: %w", err)
		}
		if err := apply(queries, tenant, actor, record); err != nil {
			return err
		}
		if err := requireWrite(ctx, scope.Tenant.String(), accessStore); err != nil {
			return err
		}
		result, err = readWalkIn(ctx, queries, tenant, pgtype.UUID{}, recordID, establishment.TimeZone)
		return err
	})
	return result, err
}

func applyWalkInCorrection(ctx context.Context, queries *db.Queries, tenant, actor pgtype.UUID, record db.LockWalkInRow, input agendaCompletionCorrection, now func() time.Time) error {
	charged := int32(*input.ChargedAmountCents)
	if record.WalkInVersion.Int64 != input.Reference.Version {
		// The same actor can recover the exact correction only while it remains current.
		previous, err := queries.GetWalkInCorrection(ctx, db.GetWalkInCorrectionParams{
			EstablishmentID: tenant, WalkInID: record.ID, PreviousVersion: input.Reference.Version,
		})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("read walk-in correction: %w", err)
		}
		if err == nil && previous.CorrectedBy == actor && previous.Reason == input.Reason &&
			previous.NewChargedAmountCents == charged && previous.NewPaymentMethod.String == input.PaymentMethod &&
			previous.NewScheduleVersion == record.WalkInVersion.Int64 {
			return nil
		}
		return errWalkInChanged
	}
	if record.VoidedAt.Valid {
		return errWalkInChanged
	}
	if record.ChargedAmountCents == charged && record.PaymentMethod.String == input.PaymentMethod {
		return nil
	}
	at := now()
	advanced, err := queries.AdvanceWalkInVersion(ctx, db.AdvanceWalkInVersionParams{
		EstablishmentID: tenant, WalkInID: record.ID, PreviousVersion: input.Reference.Version,
	})
	if err != nil {
		return fmt.Errorf("advance walk-in version: %w", err)
	}
	if advanced != 1 {
		return errWalkInChanged
	}
	// The correction keeps the rule recorded at registration, even if the current configuration differs.
	rule := professionals.CommissionRuleFromColumns(record.CommissionRateBasisPoints, record.CommissionRuleAmountCents)
	return writeReceiptCorrection(ctx, queries, tenant, actor, record.ID, rule, input, at)
}

func applyWalkInVoid(ctx context.Context, queries *db.Queries, tenant, actor pgtype.UUID, record db.LockWalkInRow, input agendaCompletionVoid, now func() time.Time) error {
	if record.VoidedAt.Valid {
		// A void is final, so its version always follows the one it was requested for.
		if record.WalkInVersion.Int64 == input.Reference.Version+1 && record.VoidedBy == actor && record.VoidReason.String == input.Reason {
			return nil
		}
		return errWalkInChanged
	}
	written, err := queries.VoidWalkIn(ctx, db.VoidWalkInParams{
		EstablishmentID: tenant, WalkInID: record.ID, VoidedAt: dbTime(now()), VoidedBy: actor,
		VoidReason: pgtype.Text{String: input.Reason, Valid: true}, PreviousVersion: input.Reference.Version,
	})
	if err != nil {
		return fmt.Errorf("void walk-in: %w", err)
	}
	if written != 1 {
		return errWalkInChanged
	}
	return nil
}
