package appointments

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestReschedulingKeepsReservationTermsOnlyWhileTheServiceStays(t *testing.T) {
	currentService, otherService := uuid.New(), uuid.New()
	reserved := BookingTerms{PriceCents: 4000, DurationMinutes: 30}
	catalog := BookingTerms{PriceCents: 5500, DurationMinutes: 45}
	reservation := ReschedulingReservation{ServiceID: currentService, BookingTerms: reserved}
	for _, test := range []struct {
		name    string
		service uuid.UUID
		want    BookingTerms
	}{
		{"same service keeps the reserved price and duration", currentService, reserved},
		{"another service uses the current catalog terms", otherService, catalog},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := reschedulingTerms(reservation, test.service, catalog); got != test.want {
				t.Fatalf("reschedulingTerms() = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestReschedulingWindowUsesTheCurrentStartAndElapsedMinutes(t *testing.T) {
	now := time.Date(2030, time.January, 5, 23, 45, 0, 500, time.FixedZone("GMT-3", -3*3600))
	for _, test := range []struct {
		name     string
		state    string
		until    time.Duration
		deadline int32
		want     error
	}{
		{"future without deadline", "scheduled", time.Nanosecond, 0, nil},
		{"at start without deadline", "scheduled", 0, 0, errReschedulingNotFound},
		{"already started", "scheduled", -time.Minute, 30, errReschedulingNotFound},
		{"not scheduled", "canceled", 24 * time.Hour, 0, errReschedulingNotFound},
		{"exact deadline across local midnight", "scheduled", 30 * time.Minute, 30, nil},
		{"just short of the deadline", "scheduled", 30*time.Minute - time.Nanosecond, 30, errReschedulingDeadlinePassed},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := checkReschedulingWindow(test.state, now.Add(test.until).UTC(), now, test.deadline)
			if !errors.Is(err, test.want) {
				t.Fatalf("checkReschedulingWindow() = %v, want %v", err, test.want)
			}
		})
	}
}
