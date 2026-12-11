package finance

import "testing"

func TestAverageTicketRoundsHalfUp(t *testing.T) {
	for _, test := range []struct {
		name             string
		revenue, count   int64
		wantAverageCents int64
	}{
		{"no services is zero", 0, 0, 0},
		{"only free services", 0, 3, 0},
		{"exact division", 9_000, 3, 3_000},
		{"below half a cent rounds down", 1_000, 3, 333},
		{"exactly half a cent rounds up", 1_001, 2, 501},
		{"above half a cent rounds up", 2_000, 3, 667},
		{"free services lower the average", 5_000, 2, 2_500},
	} {
		t.Run(test.name, func(t *testing.T) {
			summary := newSummary(test.count, test.revenue, 0)
			if summary.AverageTicketCents != test.wantAverageCents {
				t.Fatalf("average = %d, want %d", summary.AverageTicketCents, test.wantAverageCents)
			}
		})
	}
}
