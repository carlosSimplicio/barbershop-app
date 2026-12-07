package phone

import "strings"

func NormalizeBrazilian(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", false
	}
	hasInternationalPrefix := strings.HasPrefix(value, "+")
	digits := make([]byte, 0, len(value))
	for index, character := range value {
		switch {
		case character >= '0' && character <= '9':
			digits = append(digits, byte(character))
		case character == '+' && index == 0:
		case character == ' ' || character == '\t' || character == '\n' || character == '\r' || character == '(' || character == ')' || character == '-' || character == '.':
		default:
			return "", false
		}
	}
	if hasInternationalPrefix {
		if len(digits) < 2 || string(digits[:2]) != "55" {
			return "", false
		}
		digits = digits[2:]
	} else if len(digits) == 12 || len(digits) == 13 {
		if string(digits[:2]) != "55" {
			return "", false
		}
		digits = digits[2:]
	}
	if len(digits) != 10 && len(digits) != 11 {
		return "", false
	}
	return "+55" + string(digits), true
}
