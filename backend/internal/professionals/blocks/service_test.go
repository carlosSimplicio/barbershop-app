package blocks

import (
	"testing"
	"time"
)

func TestScheduleBlockStatusUsesInclusiveStartAndExclusiveEnd(t *testing.T) {
	startsAt := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	endsAt := startsAt.Add(time.Hour)
	block := Block{StartsAt: startsAt, EndsAt: endsAt}
	for _, scenario := range []struct {
		now  time.Time
		want Status
	}{
		{startsAt.Add(-time.Microsecond), Upcoming},
		{startsAt, Ongoing},
		{endsAt.Add(-time.Microsecond), Ongoing},
		{endsAt, Ended},
	} {
		if got := block.statusAt(scenario.now); got != scenario.want {
			t.Errorf("status at %s = %q, want %q", scenario.now, got, scenario.want)
		}
	}
	block.CancelledAt = &startsAt
	if got := block.statusAt(endsAt); got != Cancelled {
		t.Errorf("cancelled block at end = %q", got)
	}
}
