package expenses

import (
	"context"
	"encoding/json"
	"time"

	"barbershop-app/backend/internal/auth"
)

const editDigestDomain = "expense-edit:request"

// expenseEdit holds the informed fields. Nil keeps the current value.
type expenseEdit struct {
	Description *string
	Category    *categoryReference
	AmountCents *int64
	PlannedDate *time.Time
	PaidDate    *time.Time
}

func (service *Service) edit(ctx context.Context, principal auth.Principal, reference expenseReference, edit expenseEdit) (expenseConfirmation, error) {
	if edit.Description != nil {
		description, err := normalizeDescription(*edit.Description)
		if err != nil {
			return expenseConfirmation{}, err
		}
		edit.Description = &description
	}
	if edit.AmountCents != nil && !isAmountValid(*edit.AmountCents) {
		return expenseConfirmation{}, errInvalidAmount
	}
	// A stable field order preserves omitted values independently of the stored expense.
	request, err := json.Marshal([]any{edit.Description, edit.Category, edit.AmountCents, edit.PlannedDate, edit.PaidDate})
	if err != nil {
		return expenseConfirmation{}, err
	}
	return service.change(ctx, principal, reference, expenseChange{
		Kind: changeEdited, Apply: edit.apply, EditRequestDigest: service.keys.Key(editDigestDomain, string(request)),
	})
}

// apply never changes the status. The store checks the category, only when it differs from the current one.
func (edit expenseEdit) apply(current expense, today time.Time) (expense, error) {
	if current.Status == statusCanceled {
		return expense{}, errExpenseChanged
	}
	if edit.PaidDate != nil {
		if current.Status != statusPaid {
			return expense{}, errUnexpectedPaidDate
		}
		if err := validatePaidDate(*edit.PaidDate, today); err != nil {
			return expense{}, err
		}
	}
	if current.Status == statusPaid && edit.PlannedDate != nil && edit.PlannedDate.Before(EarliestPaidExpenseDate) {
		return expense{}, errEarlyPlannedDate
	}
	next := edit.merge(current)
	// An overdue expense can keep its date while other fields change.
	if current.Status == statusPlanned && !next.PlannedDate.Equal(current.PlannedDate) && next.PlannedDate.Before(today) {
		return expense{}, errPastPlannedDate
	}
	return next, nil
}

func (edit expenseEdit) merge(current expense) expense {
	if edit.Description != nil {
		current.Description = *edit.Description
	}
	if edit.Category != nil {
		current.Category = category{DefaultCode: edit.Category.DefaultCode, ID: edit.Category.ID}
	}
	if edit.AmountCents != nil {
		current.AmountCents = int32(*edit.AmountCents)
	}
	if edit.PlannedDate != nil {
		current.PlannedDate = *edit.PlannedDate
	}
	if edit.PaidDate != nil {
		current.PaidDate = edit.PaidDate
	}
	return current
}

// hasSameValues compares what the history records.
func (item expense) hasSameValues(other expense) bool {
	samePaidDate := item.PaidDate == nil && other.PaidDate == nil ||
		item.PaidDate != nil && other.PaidDate != nil && item.PaidDate.Equal(*other.PaidDate)
	return samePaidDate && item.Description == other.Description && item.Category.reference() == other.Category.reference() &&
		item.AmountCents == other.AmountCents && item.PlannedDate.Equal(other.PlannedDate) && item.Status == other.Status
}
