// Package finance reads the service records that make up revenue and commissions.
package finance

import (
	"fmt"
	"net/url"
	"time"
)

// MaxPeriodDays bounds a query to one year, leap years included, so period totals stay predictable.
const MaxPeriodDays = 366

const hoursPerDay = 24

// PeriodError is a refusal of one of the dates of a period, with the message every financial view shows.
type PeriodError struct {
	Field   string
	Code    string
	Message string
}

func (refusal *PeriodError) Error() string {
	return "invalid financial period " + refusal.Field + ": " + refusal.Code
}

var (
	errStartDateRequired = &PeriodError{"start_date", "required", "Informe a data inicial do período."}
	errEndDateRequired   = &PeriodError{"end_date", "required", "Informe a data final do período."}
	errPeriodOrder       = &PeriodError{"end_date", "invalid_period", "Informe uma data final igual ou posterior à inicial."}
	errPeriodTooLong     = &PeriodError{"end_date", "period_too_long", fmt.Sprintf("Informe um período de até %d dias.", MaxPeriodDays)}
)

// Period is an inclusive range of civil dates in the establishment's time zone.
// Both dates are kept at UTC midnight, so they carry no instant of their own.
type Period struct {
	Start time.Time
	End   time.Time
}

// ReadPeriodDate reads an optional civil date from a query. An absent parameter returns nil.
func ReadPeriodDate(values url.Values, field string) (*time.Time, error) {
	dates, present := values[field]
	if !present {
		return nil, nil
	}
	if len(dates) == 1 {
		date, err := time.Parse(time.DateOnly, dates[0])
		if err == nil && date.Format(time.DateOnly) == dates[0] {
			return &date, nil
		}
	}
	return nil, &PeriodError{field, "invalid_date", "Informe uma única data válida no formato AAAA-MM-DD."}
}

// RequestedPeriod validates the optional dates of a query. A nil period means the default one,
// which depends on the establishment's current civil date.
func RequestedPeriod(start, end *time.Time) (*Period, error) {
	switch {
	case start == nil && end == nil:
		return nil, nil
	case start == nil:
		return nil, errStartDateRequired
	case end == nil:
		return nil, errEndDateRequired
	}
	period := Period{Start: civilDate(*start), End: civilDate(*end)}
	if period.End.Before(period.Start) {
		return nil, errPeriodOrder
	}
	if period.days() > MaxPeriodDays {
		return nil, errPeriodTooLong
	}
	return &period, nil
}

// DefaultPeriod runs from the first day of the current month to the current day, both in the given zone.
func DefaultPeriod(now time.Time, location *time.Location) Period {
	year, month, day := now.In(location).Date()
	return Period{
		Start: time.Date(year, month, 1, 0, 0, 0, 0, time.UTC),
		End:   time.Date(year, month, day, 0, 0, 0, 0, time.UTC),
	}
}

func (period Period) days() int {
	return int(period.End.Sub(period.Start).Hours()/hoursPerDay) + 1
}

func civilDate(value time.Time) time.Time {
	year, month, day := value.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}
