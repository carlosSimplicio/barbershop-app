package appointments

import (
	"errors"
	"testing"
	"time"
)

func TestStartedAppointmentTimingAtScheduledStart(t *testing.T) {
	start := time.Date(2027, time.January, 4, 9, 0, 0, 0, time.FixedZone("UTC-3", -3*60*60))
	if err := validateAppointmentStarted(start, start.Add(-time.Nanosecond).UTC()); !errors.Is(err, errAgendaAppointmentNotStarted) {
		t.Fatalf("appointment before start: %v", err)
	}
	for _, at := range []time.Time{start.UTC(), start.Add(time.Hour).UTC()} {
		if err := validateAppointmentStarted(start, at); err != nil {
			t.Fatalf("appointment at %s: %v", at, err)
		}
	}
}
