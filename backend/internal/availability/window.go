package availability

import (
	"slices"
	"time"

	"barbershop-app/backend/internal/professionals/schedule"
)

const secondsPerDay = int64(24 * time.Hour / time.Second)

type BookingWindow struct {
	earliestStart time.Time
	lastDate      *time.Time
	location      *time.Location
}

func NewBookingWindow(reference time.Time, location *time.Location, minimumLeadMinutes, maximumHorizonDays *int32) BookingWindow {
	window := BookingWindow{earliestStart: reference, location: location}
	if minimumLeadMinutes != nil {
		// Full int32 minutes do not fit in a nanosecond-based time.Duration.
		seconds := int64(*minimumLeadMinutes) * int64(time.Minute/time.Second)
		window.earliestStart = time.Unix(reference.Unix()+seconds, int64(reference.Nanosecond()))
	}
	if maximumHorizonDays != nil {
		today := civilDate(reference.In(location))
		// Compute on the UTC calendar so DST cannot change the number of dates.
		lastDate := time.Unix(today.Unix()+int64(*maximumHorizonDays)*secondsPerDay, 0)
		window.lastDate = &lastDate
	}
	return window
}

func (window BookingWindow) candidatesOn(date time.Time, durationMinutes int32) []Slot {
	return slices.DeleteFunc(candidateSlots(date, window.location, durationMinutes), func(slot Slot) bool {
		return !window.accepts(slot)
	})
}

// SlotAt validates a concrete start against the local grid, booking window and work periods.
func (window BookingWindow) SlotAt(start time.Time, durationMinutes int32, periods []schedule.Period) (Slot, bool) {
	local := start.In(window.location)
	if time.Duration(local.Minute())*time.Minute%startGrid != 0 || local.Second() != 0 || local.Nanosecond() != 0 {
		return Slot{}, false
	}
	// The availability query can address only four-digit local years.
	if !fitsRFC3339(civilDate(local)) {
		return Slot{}, false
	}
	slot := slotWithDuration(start, time.Duration(durationMinutes)*time.Minute)
	if !window.accepts(slot) || len(periods) == 0 || !workCoverage(periods).covers(slot, window.location) {
		return Slot{}, false
	}
	return slot, true
}

func (window BookingWindow) accepts(slot Slot) bool {
	return slot.EndsAt.After(slot.StartsAt) && window.AllowsStart(slot.StartsAt) &&
		fitsRFC3339(slot.StartsAt) && fitsRFC3339(slot.EndsAt)
}

// AllowsStart checks the notice and horizon against the window's reference time.
func (window BookingWindow) AllowsStart(start time.Time) bool {
	return !start.Before(window.earliestStart) &&
		(window.lastDate == nil || !civilDate(start.In(window.location)).After(*window.lastDate))
}

func fitsRFC3339(instant time.Time) bool {
	year := instant.UTC().Year()
	return year >= 0 && year <= 9999
}

func civilDate(local time.Time) time.Time {
	year, month, day := local.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}
