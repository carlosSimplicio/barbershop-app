package appointments

import (
	"errors"
	"testing"
	"time"
)

func TestWalkInOccurrenceFollowsTheEstablishmentDay(t *testing.T) {
	for _, zone := range []string{"America/Noronha", "America/Sao_Paulo", "America/Manaus", "America/Rio_Branco"} {
		t.Run(zone, func(t *testing.T) {
			location, err := time.LoadLocation(zone)
			if err != nil {
				t.Fatal(err)
			}
			midnight := time.Date(2027, time.January, 5, 0, 0, 0, 0, location)
			for _, test := range []struct {
				name                 string
				occurredAt, at       time.Time
				restrictProfessional bool
				expected             error
			}{
				{"now", midnight.Add(time.Hour), midnight.Add(time.Hour), true, nil},
				{"first instant of the day", midnight, midnight.Add(23 * time.Hour), true, nil},
				{"last instant of yesterday", midnight.Add(-time.Nanosecond), midnight, true, nil},
				{"first instant of yesterday at the end of today", midnight.AddDate(0, 0, -1), midnight.Add(24*time.Hour - time.Nanosecond), true, nil},
				{"last instant of the day before yesterday", midnight.AddDate(0, 0, -1).Add(-time.Nanosecond), midnight, true, errWalkInTooOld},
				{"same day of another year", midnight.AddDate(-1, 0, 0), midnight, true, errWalkInTooOld},
				{"older day for the owner", midnight.AddDate(0, 0, -30), midnight, false, nil},
				{"future for the professional", midnight.Add(time.Nanosecond), midnight, true, errWalkInFuture},
				{"future for the owner", midnight.Add(time.Nanosecond), midnight, false, errWalkInFuture},
			} {
				t.Run(test.name, func(t *testing.T) {
					// Requests carry any offset, so the civil day must come from the establishment.
					err := validateWalkInOccurrence(test.occurredAt.UTC(), test.at.UTC(), location, test.restrictProfessional)
					if !errors.Is(err, test.expected) {
						t.Fatalf("got %v, want %v", err, test.expected)
					}
				})
			}
		})
	}
}
