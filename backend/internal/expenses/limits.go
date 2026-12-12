// Package expenses manages the expenses of an establishment and their categories.
package expenses

import "time"

const (
	MaxCategoryNameCodePoints = 60
	MaxDescriptionCodePoints  = 120
	MinAmountCents            = 1
	MaxAmountCents            = 999_999_999
)

// EarliestPaidExpenseDate refuses years typed with two digits, such as 0026, in the dates of a paid expense.
var EarliestPaidExpenseDate = time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC)
