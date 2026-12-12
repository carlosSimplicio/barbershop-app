// Package expenses manages the expenses of an establishment and their categories.
package expenses

const (
	MaxCategoryNameCodePoints = 60
	MaxDescriptionCodePoints  = 120
	MinAmountCents            = 1
	MaxAmountCents            = 999_999_999
)
