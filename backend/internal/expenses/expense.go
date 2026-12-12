package expenses

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	statusPlanned  = "planned"
	statusPaid     = "paid"
	statusCanceled = "canceled"
)

const (
	changeCreated         = "created"
	changeEdited          = "edited"
	changePaid            = "paid"
	changePaymentReverted = "payment_reverted"
	changeCanceled        = "canceled"
)

var (
	errMalformedQuery    = errors.New("expense query is malformed")
	errStalePrincipal    = errors.New("expense author is no longer authorized")
	errExpenseNotFound   = errors.New("expense not found")
	errExpenseChanged    = errors.New("expense changed or does not accept this action")
	errTimeZoneChanged   = errors.New("establishment time zone changed")
	errOperationConflict = errors.New("expense operation key was used with other data")
)

// categoryReference points to a default category by code or to a custom one by ID.
type categoryReference struct {
	DefaultCode string
	ID          uuid.UUID
}

// expenseValues holds what the owner informs. Dates are civil dates kept at UTC midnight.
type expenseValues struct {
	Description string
	Category    categoryReference
	AmountCents int64
	PlannedDate time.Time
	PaidDate    *time.Time // Nil unless the expense was paid.
	Status      string
}

type expense struct {
	ID                 uuid.UUID
	Version            int64
	Description        string
	Category           category
	AmountCents        int32
	PlannedDate        time.Time
	PaidDate           *time.Time
	Status             string
	Overdue            bool
	CanceledAt         *time.Time
	CancellationReason string
}

type expenseConfirmation struct {
	Expense  expense
	TimeZone string
}

// parseCategoryReference accepts any code PostgreSQL can look up. Unknown ones are refused with the unavailable categories.
func parseCategoryReference(value string) (categoryReference, error) {
	if value == "" || strings.ContainsRune(value, 0) {
		return categoryReference{}, errCategoryUnavailable
	}
	if id, err := uuid.Parse(value); err == nil {
		return categoryReference{ID: id}, nil
	}
	return categoryReference{DefaultCode: value}, nil
}

// normalizeValues applies every rule that does not depend on the current day or on stored data.
func normalizeValues(values expenseValues) (expenseValues, error) {
	var err error
	if values.Description, err = normalizeDescription(values.Description); err != nil {
		return expenseValues{}, err
	}
	if !isAmountValid(values.AmountCents) {
		return expenseValues{}, errInvalidAmount
	}
	switch {
	case values.Status != statusPlanned && values.Status != statusPaid:
		return expenseValues{}, errInvalidStatus
	case values.Status == statusPaid && values.PaidDate == nil:
		return expenseValues{}, errPaidDateRequired
	case values.Status == statusPlanned && values.PaidDate != nil:
		return expenseValues{}, errUnexpectedPaidDate
	}
	return values, nil
}

func normalizeDescription(description string) (string, error) {
	description = strings.TrimSpace(description)
	if description == "" || !utf8.ValidString(description) || strings.ContainsRune(description, 0) || utf8.RuneCountInString(description) > MaxDescriptionCodePoints {
		return "", errInvalidDescription
	}
	return description, nil
}

func isAmountValid(cents int64) bool {
	return cents >= MinAmountCents && cents <= MaxAmountCents
}

// validateNewDates applies the rules of a new expense. The planned date of a paid one can be past or future.
func validateNewDates(values expenseValues, today time.Time) error {
	if values.Status == statusPlanned && values.PlannedDate.Before(today) {
		return errPastPlannedDate
	}
	if values.Status == statusPaid && values.PlannedDate.Before(EarliestPaidExpenseDate) {
		return errEarlyPlannedDate
	}
	if values.PaidDate != nil {
		return validatePaidDate(*values.PaidDate, today)
	}
	return nil
}

func validatePaidDate(paidDate, today time.Time) error {
	if paidDate.Before(EarliestPaidExpenseDate) {
		return errEarlyPaidDate
	}
	if paidDate.After(today) {
		return errFuturePaidDate
	}
	return nil
}

// civilToday returns the current civil date of the establishment at UTC midnight, like the dates it is compared with.
func civilToday(now time.Time, location *time.Location) time.Time {
	year, month, day := now.In(location).Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}
