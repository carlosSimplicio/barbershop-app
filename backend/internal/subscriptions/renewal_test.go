package subscriptions

import (
	"testing"
	"time"
)

func TestRenewalRetryDelayGrowsAndRemainsBounded(t *testing.T) {
	for _, test := range []struct {
		attempt int32
		delay   time.Duration
	}{
		{1, time.Minute}, {2, 2 * time.Minute}, {6, 32 * time.Minute}, {7, time.Hour}, {1000, time.Hour},
	} {
		if got := retryDelay(test.attempt); got != test.delay {
			t.Errorf("attempt %d delay = %s, want %s", test.attempt, got, test.delay)
		}
	}
}
