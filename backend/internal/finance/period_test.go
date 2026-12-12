package finance

import (
	"errors"
	"testing"
	"time"
)

func TestRequestedPeriodValidatesTheCivilRange(t *testing.T) {
	date := func(year int, month time.Month, day int) *time.Time {
		value := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
		return &value
	}
	for _, test := range []struct {
		name       string
		start, end *time.Time
		want       *Period
		err        error
	}{
		{"both omitted ask for the default", nil, nil, nil, nil},
		{"single day", date(2026, 12, 11), date(2026, 12, 11), &Period{*date(2026, 12, 11), *date(2026, 12, 11)}, nil},
		{"leap year at the limit", date(2024, 1, 1), date(2024, 12, 31), &Period{*date(2024, 1, 1), *date(2024, 12, 31)}, nil},
		{"one day beyond the limit", date(2025, 1, 1), date(2026, 1, 2), nil, errPeriodTooLong},
		{"future dates are accepted", date(2027, 1, 1), date(2027, 1, 31), &Period{*date(2027, 1, 1), *date(2027, 1, 31)}, nil},
		{"end before start", date(2026, 12, 11), date(2026, 12, 10), nil, errPeriodOrder},
		{"end without start", nil, date(2026, 12, 11), nil, errStartDateRequired},
		{"start without end", date(2026, 12, 11), nil, nil, errEndDateRequired},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := requestedPeriod(test.start, test.end)
			if !errors.Is(err, test.err) {
				t.Fatalf("error = %v, want %v", err, test.err)
			}
			if (got == nil) != (test.want == nil) || got != nil && *got != *test.want {
				t.Fatalf("period = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestMaxPeriodSpansAYearWithLeapDay(t *testing.T) {
	start := time.Date(2023, 3, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, MaxPeriodDays-1)
	if _, err := requestedPeriod(&start, &end); err != nil {
		t.Fatalf("period of %d days rejected: %v", MaxPeriodDays, err)
	}
	end = end.AddDate(0, 0, 1)
	if _, err := requestedPeriod(&start, &end); !errors.Is(err, errPeriodTooLong) {
		t.Fatalf("period of %d days error = %v, want %v", MaxPeriodDays+1, err, errPeriodTooLong)
	}
}

func TestDefaultPeriodUsesTheEstablishmentCivilDate(t *testing.T) {
	saoPaulo, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	noronha, err := time.LoadLocation("America/Noronha")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name       string
		now        time.Time
		location   *time.Location
		start, end string
	}{
		{"middle of the month", time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC), saoPaulo, "2026-12-01", "2026-12-11"},
		{"first day of the month", time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC), saoPaulo, "2026-12-01", "2026-12-01"},
		{"UTC already in the next month", time.Date(2027, 1, 1, 2, 59, 0, 0, time.UTC), saoPaulo, "2026-12-01", "2026-12-31"},
		{"UTC already in the next year at another offset", time.Date(2027, 1, 1, 1, 59, 0, 0, time.UTC), noronha, "2026-12-01", "2026-12-31"},
		{"local midnight of the new month", time.Date(2027, 1, 1, 2, 0, 0, 0, time.UTC), noronha, "2027-01-01", "2027-01-01"},
	} {
		t.Run(test.name, func(t *testing.T) {
			period := defaultPeriod(test.now, test.location)
			if got := period.Start.Format(time.DateOnly); got != test.start {
				t.Fatalf("start = %s, want %s", got, test.start)
			}
			if got := period.End.Format(time.DateOnly); got != test.end {
				t.Fatalf("end = %s, want %s", got, test.end)
			}
		})
	}
}
