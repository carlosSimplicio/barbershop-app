package blocks

import (
	"errors"
	"testing"
	"time"
)

func TestScheduleBlockEditPreservesElapsedStart(t *testing.T) {
	start := time.Date(2030, 4, 3, 15, 0, 0, 0, time.UTC)
	block := Block{StartsAt: start, EndsAt: start.Add(time.Hour)}
	newStart, newEnd := start.Add(time.Minute).Format(time.RFC3339), start.Add(2*time.Hour).Format(time.RFC3339)
	edit := EditInput{StartsAt: &newStart, EndsAt: &newEnd}
	updated, err := applyEdit(block, edit, time.UTC, start.Add(-time.Second))
	if err != nil || !updated.StartsAt.Equal(start.Add(time.Minute)) || !updated.EndsAt.Equal(start.Add(2*time.Hour)) {
		t.Fatalf("future edit did not update both boundaries: %+v, %v", updated, err)
	}
	if _, err = applyEdit(block, edit, time.UTC, start); err == nil {
		t.Fatal("changed start when block was already ongoing")
	}
	updated, err = applyEdit(block, EditInput{EndsAt: &newEnd}, time.UTC, start)
	if err != nil || !updated.StartsAt.Equal(start) || !updated.EndsAt.Equal(start.Add(2*time.Hour)) {
		t.Fatalf("ongoing edit failed to preserve start: %+v, %v", updated, err)
	}
	pastEnd := start.Add(time.Minute).Format(time.RFC3339)
	_, err = applyEdit(block, EditInput{EndsAt: &pastEnd}, time.UTC, start.Add(2*time.Minute))
	var field *fieldError
	if !errors.As(err, &field) || field.Field != "ends_at" {
		t.Fatalf("ongoing edit accepted an end in the past: %v", err)
	}
}
