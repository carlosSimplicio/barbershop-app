package availability

import (
	"math"
	"slices"
	"testing"
	"time"

	"barbershop-app/backend/internal/professionals/schedule"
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
			window := NewBookingWindow(now, location, test.lead, test.horizon)
			if got := window.AllowsStart(test.start); got != test.want {
				t.Fatalf("allows(%v) = %t, want %t", test.start, got, test.want)
			}
		})
	}
}

func TestSlotAtMatchesListedStartsAcrossWindowAndWorkPeriods(t *testing.T) {
	location, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	const now = "2027-11-06T05:00:00Z"
	parse := func(value string) time.Time {
		t.Helper()
		instant, err := time.Parse(time.RFC3339Nano, value)
		if err != nil {
			t.Fatal(err)
		}
		return instant
	}
	notice, horizon := int32(30), int32(1)
	window := NewBookingWindow(parse(now), location, &notice, &horizon)
	weekend := []schedule.Period{
		{Weekday: 6, StartMinute: 0, EndMinute: 1440},
		{Weekday: 7, StartMinute: 0, EndMinute: 1440},
		{Weekday: 1, StartMinute: 0, EndMinute: 30},
	}
	repeatedPeriod := []schedule.Period{{Weekday: 7, StartMinute: 90, EndMinute: 150}}
	for _, test := range []struct {
		name     string
		start    string
		duration int32
		periods  []schedule.Period
		want     bool
	}{
		{"before notice", "2027-11-06T01:15:00-04:00", 17, weekend, false},
		{"exact notice", "2027-11-06T01:30:00-04:00", 17, weekend, true},
		{"local minute outside the grid", "2027-11-06T01:31:00-04:00", 17, weekend, false},
		{"seconds outside the grid", "2027-11-06T01:30:01-04:00", 17, weekend, false},
		{"fractional instant outside the grid", "2027-11-06T01:30:00.1-04:00", 17, weekend, false},
		{"last local day crosses midnight", "2027-11-07T23:45:00-05:00", 17, weekend, true},
		{"local day beyond the horizon", "2027-11-08T00:00:00-05:00", 17, weekend, false},
		{"first occurrence of a repeated hour", "2027-11-07T01:30:00-04:00", 60, weekend, true},
		{"second occurrence of a repeated hour", "2027-11-07T01:30:00-05:00", 60, weekend, true},
		{"first occurrence falls into a break", "2027-11-07T01:30:00-04:00", 60, repeatedPeriod, false},
		{"second occurrence has full coverage", "2027-11-07T01:30:00-05:00", 60, repeatedPeriod, true},
		{"one-minute break", "2027-11-06T08:00:00-04:00", 30, []schedule.Period{
			{Weekday: 6, StartMinute: 480, EndMinute: 500}, {Weekday: 6, StartMinute: 501, EndMinute: 530},
		}, false},
		{"adjacent periods", "2027-11-06T08:00:00-04:00", 30, []schedule.Period{
			{Weekday: 6, StartMinute: 480, EndMinute: 500}, {Weekday: 6, StartMinute: 500, EndMinute: 530},
		}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			start := parse(test.start)
			slot, ok := window.SlotAt(start, test.duration, test.periods)
			if ok != test.want {
				t.Fatalf("SlotAt(%s) accepted = %t, want %t", test.start, ok, test.want)
			}
			candidates := window.candidatesOn(civilDate(start.In(location)), test.duration)
			listed := slotsWithinWorkPeriods(candidates, test.periods, location)
			index := slices.IndexFunc(listed, func(candidate Slot) bool { return candidate.StartsAt.Equal(start) })
			if (index >= 0) != ok {
				t.Fatalf("SlotAt accepted = %t, listed index = %d", ok, index)
			}
			if ok && (!slot.StartsAt.Equal(start) || !slot.EndsAt.Equal(listed[index].EndsAt) || slot.EndsAt.Sub(start) != time.Duration(test.duration)*time.Minute) {
				t.Fatalf("slot = %v, listed = %v, duration = %d minutes", slot, listed[index], test.duration)
			}
		})
	}
}

func TestSlotAtRequiresRepresentableLocalStartDate(t *testing.T) {
	location, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Fatal(err)
	}
	lastStart := time.Date(9999, time.December, 31, 14, 45, 0, 0, time.UTC)
	firstUnlistedStart := lastStart.Add(15 * time.Minute)
	window := NewBookingWindow(lastStart, location, nil, nil)
	periods := []schedule.Period{
		{Weekday: isoWeekday(lastStart.In(location)), StartMinute: 1425, EndMinute: 1440},
		{Weekday: isoWeekday(firstUnlistedStart.In(location)), StartMinute: 0, EndMinute: 60},
	}
	slot, ok := window.SlotAt(lastStart, 30, periods)
	if !ok || !slot.EndsAt.Equal(firstUnlistedStart.Add(15*time.Minute)) {
		t.Fatal("a listed start can cross into a local date outside the query range")
	}
	if _, ok := window.SlotAt(firstUnlistedStart, 15, periods); ok {
		t.Fatal("accepted a start on a local date that the public query cannot address")
	}
}
