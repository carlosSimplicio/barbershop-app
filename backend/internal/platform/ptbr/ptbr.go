// Package ptbr formats numbers for messages in Brazilian Portuguese.
package ptbr

import (
	"fmt"
	"strconv"
)

// FormatInteger groups the digits of a non-negative integer by thousands.
func FormatInteger(value int64) string {
	digits := strconv.FormatInt(value, 10)
	for position := len(digits) - 3; position > 0; position -= 3 {
		digits = digits[:position] + "." + digits[position:]
	}
	return digits
}

// FormatBRL formats a non-negative amount of cents.
func FormatBRL(cents int64) string {
	return fmt.Sprintf("R$ %s,%02d", FormatInteger(cents/100), cents%100)
}
