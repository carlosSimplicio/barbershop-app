package expenses

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"time"

	db "barbershop-app/backend/db/generated"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// changeExpense reads the expense after the establishment lock, which serializes every expense write.
func (store *PostgresStore) changeExpense(ctx context.Context, scope writeScope, reference expenseReference, change expenseChange, now func() time.Time, requireWrite writeCheck) (expenseConfirmation, error) {
	var result expenseConfirmation
	err := store.write(ctx, scope, requireWrite, func(transaction writeTransaction) error {
		at := now()
		current, err := transaction.readExpense(ctx, dbUUID(reference.ID), at)
		if err != nil {
			return err
		}
		if current.Expense.Version != reference.Version {
			repeated, err := transaction.isRepeated(ctx, current.Expense, reference, change)
			if err != nil {
				return err
			}
			if !repeated {
				return errExpenseChanged
			}
			result = current
			return nil
		}
		next, err := change.Apply(current.Expense, civilToday(at, transaction.location))
		if err != nil {
			return err
		}
		if next.hasSameValues(current.Expense) {
			result = current
			return nil
		}
		// An expense can keep a category deactivated after it was chosen.
		if category := next.Category.reference(); category != current.Expense.Category.reference() {
			if err := transaction.lockCategory(ctx, category); err != nil {
				return err
			}
		}
		if err := transaction.updateExpense(ctx, next, at); err != nil {
			return err
		}
		if err := transaction.recordChange(ctx, dbUUID(reference.ID), change, &current.Expense, at); err != nil {
			return err
		}
		result, err = transaction.readExpense(ctx, dbUUID(reference.ID), at)
		return err
	})
	return result, err
}

// isRepeated recognizes the same request from the same author, only while its result is the current version.
func (transaction writeTransaction) isRepeated(ctx context.Context, current expense, reference expenseReference, change expenseChange) (bool, error) {
	last, err := transaction.queries.GetExpenseChange(ctx, db.GetExpenseChangeParams{
		EstablishmentID: transaction.tenant, ExpenseID: dbUUID(reference.ID), NewVersion: current.Version,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read current expense change: %w", err)
	}
	if !last.PreviousVersion.Valid || last.PreviousVersion.Int64 != reference.Version || last.Kind != change.Kind ||
		last.ChangedBy != transaction.actor || last.Reason.String != change.Reason {
		return false, nil
	}
	if change.Kind == changeEdited {
		return len(last.EditRequestDigest) != 0 && subtle.ConstantTimeCompare(last.EditRequestDigest, change.EditRequestDigest) == 1, nil
	}
	return change.Produced(current), nil
}

// updateExpense advances the version that next still carries from the read.
func (transaction writeTransaction) updateExpense(ctx context.Context, next expense, at time.Time) error {
	parameters := db.UpdateExpenseParams{
		EstablishmentID: transaction.tenant, ID: dbUUID(next.ID), PreviousVersion: next.Version,
		Description: next.Description, AmountCents: next.AmountCents, PlannedDate: dbDate(&next.PlannedDate),
		Status: next.Status, PaidDate: dbDate(next.PaidDate),
	}
	parameters.DefaultCategoryCode, parameters.CategoryID = categoryColumns(next.Category.reference())
	if next.Status == statusCanceled {
		parameters.CanceledAt, parameters.CanceledBy = dbTime(at), transaction.actor
		parameters.CancellationReason = pgtype.Text{String: next.CancellationReason, Valid: true}
	}
	updated, err := transaction.queries.UpdateExpense(ctx, parameters)
	if err != nil {
		return fmt.Errorf("update expense: %w", err)
	}
	if updated != 1 {
		return errors.New("expense was not updated")
	}
	return nil
}
