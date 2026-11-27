package blocks

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	MaxReasonCodePoints = 250
	maxRFC3339Year      = 9999
)

func validateNewInterval(start, end string, location *time.Location, now time.Time) (time.Time, time.Time, error) {
	startsAt, err := parseBlockTime("starts_at", start, location)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	if startsAt.Before(now) {
		return time.Time{}, time.Time{}, startInPast()
	}
	endsAt, err := parseBlockTime("ends_at", end, location)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	if !endsAt.After(startsAt) {
		return time.Time{}, time.Time{}, invalidEnd()
	}
	return startsAt, endsAt, nil
}

func parseBlockTime(field, value string, location *time.Location) (time.Time, error) {
	instant, err := time.Parse(time.RFC3339, value)
	validFormat := err == nil && (instant.Format(time.RFC3339) == value ||
		instant.Format("2006-01-02T15:04:05-07:00") == value)
	if validFormat && instant.Year() > 0 && instant.Second() == 0 && instant.Nanosecond() == 0 {
		_, suppliedOffset := instant.Zone()
		_, establishmentOffset := instant.In(location).Zone()
		utc := instant.UTC()
		// A four-digit local year can cross the representable year boundary in UTC.
		if suppliedOffset == establishmentOffset && utc.Year() >= 0 && utc.Year() <= maxRFC3339Year {
			return utc, nil
		}
	}
	return time.Time{}, &fieldError{Field: field, Code: "invalid_block_time", Message: "Informe data e hora com precisão de minuto no fuso do estabelecimento."}
}

func invalidEnd() error {
	return &fieldError{Field: "ends_at", Code: "invalid_end", Message: "Informe um fim posterior ao início e ao horário atual."}
}

func startInPast() error {
	return &fieldError{Field: "starts_at", Code: "start_in_past", Message: "Informe um início a partir do horário atual."}
}

func normalizeReason(reason string) (*string, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, nil
	}
	if !utf8.ValidString(reason) || utf8.RuneCountInString(reason) > MaxReasonCodePoints || strings.ContainsRune(reason, 0) {
		return nil, &fieldError{Field: "reason", Code: "invalid_reason", Message: fmt.Sprintf("Informe um motivo com até %d caracteres válidos.", MaxReasonCodePoints)}
	}
	return &reason, nil
}
