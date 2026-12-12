package expenses

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"barbershop-app/backend/internal/auth"

	"github.com/google/uuid"
)

// expenseReference names the expense and the version the owner was looking at.
type expenseReference struct {
	ID      uuid.UUID
	Version int64
}

// expenseChange describes one change of an existing expense. The store applies it under the locks.
type expenseChange struct {
	Kind              string
	Reason            string // Empty when the kind does not take one.
	EditRequestDigest []byte // Edits need the original field set to recognize a replay.
	// Apply returns the expense after the change, or the refusal. It receives the current day of the establishment.
	Apply func(current expense, today time.Time) (expense, error)
	// Produced compares the requested values for transitions that do not use an edit digest.
	Produced func(current expense) bool
}

func (service *Service) pay(ctx context.Context, principal auth.Principal, reference expenseReference, paidDate time.Time) (expenseConfirmation, error) {
	return service.change(ctx, principal, reference, paymentChange(paidDate))
}

func (service *Service) revertPayment(ctx context.Context, principal auth.Principal, reference expenseReference, reason string) (expenseConfirmation, error) {
	reason, err := normalizeReason(reason)
	if err != nil {
		return expenseConfirmation{}, err
	}
	return service.change(ctx, principal, reference, paymentReversalChange(reason))
}

func (service *Service) cancel(ctx context.Context, principal auth.Principal, reference expenseReference, reason string) (expenseConfirmation, error) {
	reason, err := normalizeReason(reason)
	if err != nil {
		return expenseConfirmation{}, err
	}
	return service.change(ctx, principal, reference, cancellationChange(reason))
}

func (service *Service) change(ctx context.Context, principal auth.Principal, reference expenseReference, change expenseChange) (expenseConfirmation, error) {
	scope, err := ownerWriteScope(principal)
	if err != nil {
		return expenseConfirmation{}, err
	}
	return service.store.changeExpense(ctx, scope, reference, change, service.now, service.access.RequireWriteWithStore)
}

func paymentChange(paidDate time.Time) expenseChange {
	return expenseChange{
		Kind: changePaid,
		Apply: func(current expense, today time.Time) (expense, error) {
			if current.Status != statusPlanned {
				return expense{}, errExpenseChanged
			}
			if err := validatePaidDate(paidDate, today); err != nil {
				return expense{}, err
			}
			current.Status, current.PaidDate = statusPaid, &paidDate
			return current, nil
		},
		Produced: func(current expense) bool {
			return current.PaidDate != nil && current.PaidDate.Equal(paidDate)
		},
	}
}

// paymentReversalChange keeps the planned date, so the expense can return already overdue.
func paymentReversalChange(reason string) expenseChange {
	return expenseChange{
		Kind: changePaymentReverted, Reason: reason,
		Apply: func(current expense, _ time.Time) (expense, error) {
			if current.Status != statusPaid {
				return expense{}, errExpenseChanged
			}
			current.Status, current.PaidDate = statusPlanned, nil
			return current, nil
		},
		// The reason, compared for every kind, is all this request informs.
		Produced: func(expense) bool { return true },
	}
}

// cancellationChange keeps every value, including the paid date. No change is accepted after it.
func cancellationChange(reason string) expenseChange {
	return expenseChange{
		Kind: changeCanceled, Reason: reason,
		Apply: func(current expense, _ time.Time) (expense, error) {
			if current.Status == statusCanceled {
				return expense{}, errExpenseChanged
			}
			current.Status, current.CancellationReason = statusCanceled, reason
			return current, nil
		},
		Produced: func(expense) bool { return true },
	}
}

func normalizeReason(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || !utf8.ValidString(reason) || strings.ContainsRune(reason, 0) {
		return "", errInvalidReason
	}
	return reason, nil
}
