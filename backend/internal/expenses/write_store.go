package expenses

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/entitlements"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// writeTransaction is open after the owner and the establishment are locked, in the order the Agenda uses.
type writeTransaction struct {
	queries       *db.Queries
	tenant        pgtype.UUID
	actor         pgtype.UUID
	establishment db.LockEstablishmentOperationalWriteRow
	location      *time.Location
}

// write runs apply under the locks and checks the write access again before committing.
func (store *PostgresStore) write(ctx context.Context, scope writeScope, requireWrite writeCheck, apply func(writeTransaction) error) error {
	return pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		transaction := writeTransaction{queries: db.New(tx), tenant: dbUUID(scope.Tenant), actor: dbUUID(scope.Actor)}
		accessStore := entitlements.NewPostgresStore(tx)
		// Password recovery can commit while an authorized request is waiting.
		owner, err := transaction.queries.LockAgendaOwnerForWrite(ctx, db.LockAgendaOwnerForWriteParams{
			EstablishmentID: transaction.tenant, UserID: transaction.actor,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return errStalePrincipal
		}
		if err != nil {
			return fmt.Errorf("lock expense author: %w", err)
		}
		if !owner.Active || owner.PasswordChangeRequired || owner.CredentialVersion != scope.CredentialVersion {
			return errStalePrincipal
		}
		if transaction.establishment, err = transaction.queries.LockEstablishmentOperationalWrite(ctx, transaction.tenant); err != nil {
			return fmt.Errorf("lock expense establishment: %w", err)
		}
		if transaction.location, err = time.LoadLocation(transaction.establishment.TimeZone); err != nil {
			return fmt.Errorf("load expense time zone: %w", err)
		}
		if err := requireWrite(ctx, scope.Tenant.String(), accessStore); err != nil {
			return err
		}
		if err := apply(transaction); err != nil {
			return err
		}
		return requireWrite(ctx, scope.Tenant.String(), accessStore)
	})
}

func (store *PostgresStore) createExpense(ctx context.Context, scope writeScope, input createInput, digest []byte, now func() time.Time, requireWrite writeCheck) (expenseConfirmation, error) {
	var result expenseConfirmation
	err := store.write(ctx, scope, requireWrite, func(transaction writeTransaction) error {
		operation, err := transaction.queries.GetExpenseCreation(ctx, db.GetExpenseCreationParams{
			EstablishmentID: transaction.tenant, OperationKey: dbUUID(input.OperationKey),
		})
		id := operation.ExpenseID
		switch {
		case err == nil:
			if subtle.ConstantTimeCompare(digest, operation.RequestDigest) != 1 {
				return errOperationConflict
			}
		case !errors.Is(err, pgx.ErrNoRows):
			return fmt.Errorf("read expense creation: %w", err)
		default:
			if id, err = transaction.insertExpense(ctx, input, digest, now); err != nil {
				return err
			}
		}
		result, err = transaction.readExpense(ctx, id, now())
		return err
	})
	return result, err
}

func (transaction writeTransaction) insertExpense(ctx context.Context, input createInput, digest []byte, now func() time.Time) (pgtype.UUID, error) {
	if input.TimeZone != transaction.establishment.TimeZone {
		return pgtype.UUID{}, errTimeZoneChanged
	}
	if err := transaction.lockCategory(ctx, input.Values.Category); err != nil {
		return pgtype.UUID{}, err
	}
	at := now()
	if err := validateNewDates(input.Values, civilToday(at, transaction.location)); err != nil {
		return pgtype.UUID{}, err
	}
	code, categoryID := categoryColumns(input.Values.Category)
	id, err := transaction.queries.InsertExpense(ctx, db.InsertExpenseParams{
		EstablishmentID: transaction.tenant, Description: input.Values.Description, DefaultCategoryCode: code, CategoryID: categoryID,
		AmountCents: int32(input.Values.AmountCents), PlannedDate: dbDate(&input.Values.PlannedDate), PaidDate: dbDate(input.Values.PaidDate),
		Status: input.Values.Status, CreatedBy: transaction.actor, CreatedAt: dbTime(at),
	})
	if err != nil {
		return pgtype.UUID{}, fmt.Errorf("insert expense: %w", err)
	}
	if err := transaction.recordChange(ctx, id, changeCreated, "", nil, at); err != nil {
		return pgtype.UUID{}, err
	}
	if err := transaction.queries.RecordExpenseCreation(ctx, db.RecordExpenseCreationParams{
		EstablishmentID: transaction.tenant, OperationKey: dbUUID(input.OperationKey), ExpenseID: id, RequestDigest: digest,
	}); err != nil {
		return pgtype.UUID{}, fmt.Errorf("record expense creation: %w", err)
	}
	if !transaction.establishment.OperationalDataStartedAt.Valid {
		updated, err := transaction.queries.MarkEstablishmentOperationalDataStarted(ctx, db.MarkEstablishmentOperationalDataStartedParams{
			ID: transaction.tenant, OperationalDataStartedAt: dbTime(at),
		})
		if err != nil {
			return pgtype.UUID{}, fmt.Errorf("mark operational data: %w", err)
		}
		if updated != 1 {
			return pgtype.UUID{}, errors.New("operational marker was not updated")
		}
	}
	return id, nil
}

// lockCategory keeps the category active until the expense is stored.
func (transaction writeTransaction) lockCategory(ctx context.Context, reference categoryReference) error {
	var err error
	if reference.DefaultCode != "" {
		_, err = transaction.queries.GetExpenseDefaultCategory(ctx, reference.DefaultCode)
	} else {
		_, err = transaction.queries.LockActiveExpenseCategory(ctx, db.LockActiveExpenseCategoryParams{
			EstablishmentID: transaction.tenant, ID: dbUUID(reference.ID),
		})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return errCategoryUnavailable
	}
	if err != nil {
		return fmt.Errorf("lock expense category: %w", err)
	}
	return nil
}

// recordChange copies the current values from the expense, so call it after writing them.
// Previous is nil only when the expense was just created.
func (transaction writeTransaction) recordChange(ctx context.Context, id pgtype.UUID, kind, reason string, previous *expense, at time.Time) error {
	parameters := db.RecordExpenseChangeParams{
		EstablishmentID: transaction.tenant, ExpenseID: id, Kind: kind, ChangedBy: transaction.actor, ChangedAt: dbTime(at),
		Reason: pgtype.Text{String: reason, Valid: reason != ""},
	}
	if previous != nil {
		parameters.PreviousVersion = pgtype.Int8{Int64: previous.Version, Valid: true}
		parameters.PreviousDescription = pgtype.Text{String: previous.Description, Valid: true}
		parameters.PreviousDefaultCategoryCode, parameters.PreviousCategoryID = categoryColumns(previous.Category.reference())
		parameters.PreviousAmountCents = pgtype.Int4{Int32: previous.AmountCents, Valid: true}
		parameters.PreviousPlannedDate, parameters.PreviousPaidDate = dbDate(&previous.PlannedDate), dbDate(previous.PaidDate)
		parameters.PreviousStatus = pgtype.Text{String: previous.Status, Valid: true}
	}
	recorded, err := transaction.queries.RecordExpenseChange(ctx, parameters)
	if err != nil {
		return fmt.Errorf("record expense change: %w", err)
	}
	if recorded != 1 {
		return errors.New("expense change was not recorded")
	}
	return nil
}

func (transaction writeTransaction) readExpense(ctx context.Context, id pgtype.UUID, at time.Time) (expenseConfirmation, error) {
	row, err := transaction.queries.GetExpense(ctx, db.GetExpenseParams{EstablishmentID: transaction.tenant, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return expenseConfirmation{}, errExpenseNotFound
	}
	if err != nil {
		return expenseConfirmation{}, fmt.Errorf("read expense: %w", err)
	}
	return expenseConfirmation{
		Expense: expenseFromRow(row, civilToday(at, transaction.location)), TimeZone: transaction.establishment.TimeZone,
	}, nil
}

func expenseFromRow(row db.GetExpenseRow, today time.Time) expense {
	result := expense{
		ID: row.ID.Bytes, Version: row.Version, Description: row.Description, AmountCents: row.AmountCents,
		PlannedDate: row.PlannedDate.Time, Status: row.Status, CancellationReason: row.CancellationReason.String,
		Overdue:  row.Status == statusPlanned && row.PlannedDate.Time.Before(today),
		Category: category{DefaultCode: row.DefaultCategoryCode.String, Name: row.CategoryName, Active: row.CategoryActive},
	}
	if row.CategoryID.Valid {
		result.Category.ID = row.CategoryID.Bytes
	}
	if row.PaidDate.Valid {
		result.PaidDate = &row.PaidDate.Time
	}
	if row.CanceledAt.Valid {
		canceledAt := row.CanceledAt.Time.UTC()
		result.CanceledAt = &canceledAt
	}
	return result
}

func (item category) reference() categoryReference {
	return categoryReference{DefaultCode: item.DefaultCode, ID: item.ID}
}

func categoryColumns(reference categoryReference) (pgtype.Text, pgtype.UUID) {
	return pgtype.Text{String: reference.DefaultCode, Valid: reference.DefaultCode != ""},
		pgtype.UUID{Bytes: reference.ID, Valid: reference.ID != uuid.Nil}
}

func dbDate(date *time.Time) pgtype.Date {
	if date == nil {
		return pgtype.Date{}
	}
	return pgtype.Date{Time: *date, Valid: true}
}

func dbTime(at time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: at, Valid: true}
}
