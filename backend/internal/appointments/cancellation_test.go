package appointments

import (
	"errors"
	"math"
	"testing"
	"time"
)

func TestCancellationWindowUsesElapsedMinutesAndRequiresFutureStart(t *testing.T) {
	now := time.Date(2030, time.January, 5, 23, 45, 0, 500, time.FixedZone("GMT-3", -3*3600))
	for _, test := range []struct {
		name     string
		until    time.Duration
		deadline int32
		want     error
	}{
		{"future without deadline", time.Nanosecond, 0, nil},
		{"at start without deadline", 0, 0, errPublicCancellationNotFound},
		{"already started", -time.Minute, 30, errPublicCancellationNotFound},
		{"exact minimum across local midnight", 30 * time.Minute, 30, nil},
		{"just short of the minimum", 30*time.Minute - time.Nanosecond, 30, errCancellationDeadlinePassed},
		{"maximum supported setting", time.Hour, math.MaxInt32, errCancellationDeadlinePassed},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := checkCancellationWindow(now.Add(test.until).UTC(), now, test.deadline)
			if !errors.Is(err, test.want) {
				t.Fatalf("cancellation window returned %v, want %v", err, test.want)
			}
		})
	}
}
