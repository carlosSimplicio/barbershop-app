package availability

import (
	"math"
	"testing"
	"time"
)

func TestBookingWindow(t *testing.T) {
	location, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	// It's still March 13 locally, and tomorrow loses an hour.
	now := time.Date(2027, time.March, 14, 4, 30, 0, 123, time.UTC)
	zero, lead, horizon, maximum := int32(0), int32(60), int32(1), int32(math.MaxInt32)
	lastLocalDay := time.Date(2027, time.March, 15, 3, 59, 59, 0, time.UTC)
	afterLastDay := time.Date(2027, time.March, 15, 4, 0, 0, 0, time.UTC)
	// 2,147,483,647 calendar days after March 13, 2027.
	maximumHorizonStart := time.Date(5881637, time.September, 20, 12, 0, 0, 0, location)
	maximumLeadStart := time.Date(6110, time.April, 6, 6, 37, 0, 123, time.UTC)
	tests := []struct {
		name    string
		start   time.Time
		lead    *int32
		horizon *int32
		want    bool
	}{
		{name: "past with absent lead", start: now.Add(-time.Nanosecond)},
		{name: "past with zero lead", start: now.Add(-time.Nanosecond), lead: &zero},
		{name: "reference instant with absent lead", start: now, want: true},
		{name: "reference instant with zero lead", start: now, lead: &zero, want: true},
		{name: "before minimum lead", start: now.Add(time.Hour - time.Nanosecond), lead: &lead},
		{name: "exact minimum lead", start: now.Add(time.Hour), lead: &lead, want: true},
		{name: "last local date after DST change", start: lastLocalDay, horizon: &horizon, want: true},
		{name: "next local date after DST change", start: afterLastDay, horizon: &horizon},
		{name: "no horizon", start: afterLastDay, want: true},
		{name: "maximum lead rejects tomorrow", start: now.Add(24 * time.Hour), lead: &maximum},
		{name: "exact maximum lead", start: maximumLeadStart, lead: &maximum, want: true},
		{name: "maximum horizon accepts tomorrow", start: now.Add(24 * time.Hour), horizon: &maximum, want: true},
		{name: "last day of maximum horizon", start: maximumHorizonStart, horizon: &maximum, want: true},
		{name: "day after maximum horizon", start: maximumHorizonStart.AddDate(0, 0, 1), horizon: &maximum},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			window := newBookingWindow(now, location, test.lead, test.horizon)
			if got := window.allows(test.start); got != test.want {
				t.Fatalf("allows(%v) = %t, want %t", test.start, got, test.want)
			}
		})
	}
}
