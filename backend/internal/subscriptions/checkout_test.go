package subscriptions

import (
	"testing"
	"time"
)

func TestPeriodEndKeepsTheLocalTimeAndUsesValidCalendarDates(t *testing.T) {
	location, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		start, end time.Time
		months     int32
	}{
		{time.Date(2027, time.January, 30, 22, 30, 0, 0, location), time.Date(2027, time.February, 28, 22, 30, 0, 0, location), 1},
		{time.Date(2028, time.February, 29, 9, 0, 0, 0, location), time.Date(2029, time.February, 28, 9, 0, 0, 0, location), 12},
	} {
		if got := periodEnd(test.start.UTC(), test.months, location); !got.Equal(test.end) {
			t.Errorf("period end = %s, want %s", got.In(location), test.end)
		}
	}
}
