// Package finance reads the service records that make up revenue and commissions.
package finance

import (
	"errors"
	"time"
)

// MaxPeriodDays bounds a query to one year, leap years included, so period totals stay predictable.
const MaxPeriodDays = 366

const hoursPerDay = 24

var (
	errStartDateRequired = errors.New("financial period start date is required")
	errEndDateRequired   = errors.New("financial period end date is required")
	errPeriodOrder       = errors.New("financial period ends before it starts")
	errPeriodTooLong     = errors.New("financial period is longer than allowed")
)

// Period is an inclusive range of civil dates in the establishment's time zone.
// Both dates are kept at UTC midnight, so they carry no instant of their own.
type Period struct {
	Start time.Time
	End   time.Time
}

// requestedPeriod validates the optional dates of a query. A nil period means the default one,
// which depends on the establishment's current civil date.
func requestedPeriod(start, end *time.Time) (*Period, error) {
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

// defaultPeriod runs from the first day of the current month to the current day, both in the given zone.
func defaultPeriod(now time.Time, location *time.Location) Period {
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
