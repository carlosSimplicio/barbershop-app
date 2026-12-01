package blocks

import (
	"errors"
	"testing"
	"time"
)

func TestScheduleBlockCancelRespectsEndAndPreservesPreviousCancellation(t *testing.T) {
	start := time.Date(2030, 4, 3, 15, 0, 0, 0, time.UTC)
	block := Block{StartsAt: start, EndsAt: start.Add(time.Hour)}
	for _, now := range []time.Time{start.Add(-time.Second), start, block.EndsAt.Add(-time.Microsecond)} {
		if at, err := cancellationTime(block, now); err != nil || at == nil || !at.Equal(now) {
			t.Errorf("cancelling at %s: %v, %v", now, at, err)
		}
	}
	if _, err := cancellationTime(block, block.EndsAt); !errors.Is(err, ErrBlockReadOnly) {
		t.Errorf("cancellation at exclusive end returned %v", err)
	}
	block.CancelledAt = &start
	if at, err := cancellationTime(block, block.EndsAt); err != nil || at != nil {
		t.Errorf("repeated cancellation = %v, %v, want no change", at, err)
	}
}
