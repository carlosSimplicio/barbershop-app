package availability

import (
	"slices"
	"time"
)

const secondsPerDay = int64(24 * time.Hour / time.Second)

type bookingWindow struct {
	earliestStart time.Time
	lastDate      *time.Time
	location      *time.Location
}

func newBookingWindow(reference time.Time, location *time.Location, minimumLeadMinutes, maximumHorizonDays *int32) bookingWindow {
	window := bookingWindow{earliestStart: reference, location: location}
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

func (window bookingWindow) candidatesOn(date time.Time, durationMinutes int32) []Slot {
	return slices.DeleteFunc(candidateSlots(date, window.location, durationMinutes), func(slot Slot) bool {
		return !window.allows(slot.StartsAt) || !fitsRFC3339(slot.StartsAt) || !fitsRFC3339(slot.EndsAt)
	})
}

func (window bookingWindow) allows(start time.Time) bool {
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
