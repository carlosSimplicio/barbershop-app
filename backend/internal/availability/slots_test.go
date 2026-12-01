package availability

import (
	"slices"
	"testing"
	"time"

	"barbershop-app/backend/internal/professionals/schedule"
)

func TestCalculateSlots(t *testing.T) {
	utcDate := time.Date(2027, time.January, 4, 0, 0, 0, 0, time.UTC) // Monday.
	tests := []struct {
		name     string
		duration int32
		periods  []schedule.Period
		blocks   []Slot
		want     []string
	}{
		{name: "empty work week", duration: 15},
		{
			name: "full duration outside the grid", duration: 17,
			periods: []schedule.Period{{Weekday: 1, StartMinute: 481, EndMinute: 520}},
			want:    []string{"08:15–08:32"},
		},
		{
			name: "adjacent periods", duration: 30,
			periods: []schedule.Period{
				{Weekday: 1, StartMinute: 500, EndMinute: 525},
				{Weekday: 1, StartMinute: 480, EndMinute: 500},
			},
			want: []string{"08:00–08:30", "08:15–08:45"},
		},
		{
			name: "one minute break", duration: 30,
			periods: []schedule.Period{
				{Weekday: 1, StartMinute: 480, EndMinute: 500},
				{Weekday: 1, StartMinute: 501, EndMinute: 525},
			},
		},
		{
			name: "midnight adjacency", duration: 30,
			periods: []schedule.Period{
				{Weekday: 1, StartMinute: 1425, EndMinute: 1440},
				{Weekday: 2, StartMinute: 0, EndMinute: 15},
			},
			want: []string{"23:45–00:15"},
		},
		{
			name: "total and partial overlap with touching boundaries", duration: 15,
			periods: []schedule.Period{{Weekday: 1, StartMinute: 480, EndMinute: 555}},
			blocks: []Slot{
				{StartsAt: utcDate.Add(521 * time.Minute), EndsAt: utcDate.Add(540 * time.Minute)},
				{StartsAt: utcDate.Add(495 * time.Minute), EndsAt: utcDate.Add(510 * time.Minute)},
			},
			want: []string{"08:00–08:15", "09:00–09:15"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			candidates := candidateSlots(utcDate, time.UTC, test.duration)
			slots := calculateSlots(candidates, test.periods, test.blocks, time.UTC)
			var got []string
			for _, slot := range slots {
				got = append(got, slot.StartsAt.Format("15:04")+"–"+slot.EndsAt.Format("15:04"))
			}
			if !slices.Equal(got, test.want) {
				t.Fatalf("slots = %v, want %v", got, test.want)
			}
		})
	}
}

func TestCalculateSlotsAcrossOffsetChanges(t *testing.T) {
	location, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	t.Run("a repeated start needs coverage after the clock moves back", func(t *testing.T) {
		date := time.Date(2027, time.November, 7, 0, 0, 0, 0, time.UTC)
		candidates := candidateSlots(date, location, 60)
		periods := []schedule.Period{{Weekday: 7, StartMinute: 90, EndMinute: 150}}
		slots := calculateSlots(candidates, periods, nil, location)
		want := Slot{
			StartsAt: time.Date(2027, time.November, 7, 6, 30, 0, 0, time.UTC),
			EndsAt:   time.Date(2027, time.November, 7, 7, 30, 0, 0, time.UTC),
		}
		if len(slots) != 1 || !slots[0].StartsAt.Equal(want.StartsAt) || !slots[0].EndsAt.Equal(want.EndsAt) {
			t.Fatalf("slots = %v, want [%v]", slots, want)
		}

		slots = calculateSlots(candidates, []schedule.Period{{Weekday: 7, StartMinute: 60, EndMinute: 180}}, nil, location)
		for _, hour := range []int{5, 6} {
			start := time.Date(2027, time.November, 7, hour, 30, 0, 0, time.UTC)
			if !slices.ContainsFunc(slots, func(slot Slot) bool { return slot.StartsAt.Equal(start) }) {
				t.Errorf("missing occurrence at %v", start)
			}
		}
	})
	t.Run("a full elapsed day reaches the second following local date", func(t *testing.T) {
		date := time.Date(2027, time.March, 13, 0, 0, 0, 0, time.UTC)
		candidates := candidateSlots(date, location, 1440)
		periods := []schedule.Period{
			{Weekday: 6, StartMinute: 1425, EndMinute: 1440},
			{Weekday: 7, StartMinute: 0, EndMinute: 1440},
			{Weekday: 1, StartMinute: 0, EndMinute: 45},
		}
		slots := calculateSlots(candidates, periods, nil, location)
		if len(slots) != 1 {
			t.Fatalf("slots = %v, want one slot", slots)
		}
		start := slots[0].StartsAt.In(location).Format(time.RFC3339)
		end := slots[0].EndsAt.In(location).Format(time.RFC3339)
		if start != "2027-03-13T23:45:00-05:00" || end != "2027-03-15T00:45:00-04:00" {
			t.Fatalf("slot = %s–%s", start, end)
		}
	})
	t.Run("an extrapolated leap year ends with all starts intact", func(t *testing.T) {
		date := time.Date(2104, time.December, 31, 0, 0, 0, 0, time.UTC)
		periods := []schedule.Period{{Weekday: isoWeekday(date), StartMinute: 0, EndMinute: 1440}}
		slots := calculateSlots(candidateSlots(date, location, 15), periods, nil, location)
		if len(slots) != 96 {
			t.Fatalf("got %d starts, want 96", len(slots))
		}
	})
	t.Run("nonexistent local starts are skipped", func(t *testing.T) {
		date := time.Date(2027, time.March, 14, 0, 0, 0, 0, time.UTC)
		periods := []schedule.Period{{Weekday: 7, StartMinute: 90, EndMinute: 210}}
		slots := calculateSlots(candidateSlots(date, location, 15), periods, nil, location)
		var got []string
		for _, slot := range slots {
			got = append(got, slot.StartsAt.In(location).Format("15:04"))
		}
		want := []string{"01:30", "01:45", "03:00", "03:15"}
		if !slices.Equal(got, want) {
			t.Fatalf("local starts = %v, want %v", got, want)
		}
	})
}
