package blocks

import (
	"strings"
	"testing"
	"time"
)

func TestNewScheduleBlockIntervalUsesLocalMinuteAndStartsAtOrAfterNow(t *testing.T) {
	location, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2030, 3, 1, 3, 0, 0, 0, time.UTC)
	start, end, err := validateNewInterval("2030-03-01T00:00:00-03:00", "2030-03-04T00:00:00-03:00", location, now)
	if err != nil || !start.Equal(now) || end.Sub(start) != 72*time.Hour {
		t.Fatalf("valid multi-day interval = %s, %s, %v", start, end, err)
	}
	for _, scenario := range []struct{ start, end, field string }{
		{"2030-02-28T23:59:00-03:00", "2030-03-03T00:00:00-03:00", "starts_at"},
		{"2030-03-01T00:30:01-03:00", "2030-03-03T00:00:00-03:00", "starts_at"},
		{"2030-03-01T00:30:00-04:00", "2030-03-03T00:00:00-03:00", "starts_at"},
		{"2030-03-01T00:30:00-03:00", "2030-03-01T00:30:00-03:00", "ends_at"},
		{"2030-03-01T00:30:00-03:00", "2030-03-03T00:00:00.3-03:00", "ends_at"},
		{"2030-03-01T00:30:00-03:00", "9999-12-31T23:59:00-03:00", "ends_at"},
	} {
		_, _, err := validateNewInterval(scenario.start, scenario.end, location, now)
		if failure, ok := err.(*fieldError); !ok || failure.Field != scenario.field {
			t.Errorf("interval %s–%s: got %v, want error for %s", scenario.start, scenario.end, err, scenario.field)
		}
	}
}

func TestScheduleBlockReasonTrimsAndCountsUnicodeCodePoints(t *testing.T) {
	text := strings.Repeat("🗓", MaxReasonCodePoints)
	if got, err := normalizeReason("\u2002" + text + " \n"); err != nil || got == nil || *got != text {
		t.Fatalf("reason at Unicode limit rejected or not trimmed: %v", err)
	}
	for _, input := range []string{"", " \t\u2002 "} {
		if got, err := normalizeReason(input); err != nil || got != nil {
			t.Fatalf("blank reason preserved: %v, %v", got, err)
		}
	}
	for _, input := range []string{text + "a", "a\x00b"} {
		if _, err := normalizeReason(input); err == nil {
			t.Fatal("invalid reason accepted")
		}
	}
}
