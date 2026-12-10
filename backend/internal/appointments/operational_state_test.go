package appointments

import (
	"errors"
	"testing"
	"time"
)

func TestNoShowTimingAtScheduledStart(t *testing.T) {
	start := time.Date(2027, time.January, 4, 9, 0, 0, 0, time.FixedZone("UTC-3", -3*60*60))
	if err := validateNoShowTime(start, start.Add(-time.Nanosecond).UTC()); !errors.Is(err, errAgendaAppointmentNotStarted) {
		t.Fatalf("no-show before start: %v", err)
	}
	for _, at := range []time.Time{start.UTC(), start.Add(time.Hour).UTC()} {
		if err := validateNoShowTime(start, at); err != nil {
			t.Fatalf("no-show at %s: %v", at, err)
		}
	}
}
