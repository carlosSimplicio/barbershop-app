package availability

import (
	"slices"
	"time"

	"barbershop-app/backend/internal/professionals/schedule"
)

const (
	startGrid = 15 * time.Minute
	// IANA UTC offsets fit within a day, including historical offsets.
	maxUTCOffset = 24 * time.Hour
	minutesInDay = 24 * 60
)

type Slot struct {
	StartsAt time.Time
	EndsAt   time.Time
}

// date carries the requested civil date as midnight UTC.
func candidateSlots(date time.Time, location *time.Location, durationMinutes int32) []Slot {
	nextDate := date.AddDate(0, 0, 1)
	searchEnd := nextDate.Add(maxUTCOffset)
	duration := time.Duration(durationMinutes) * time.Minute
	slots := make([]Slot, 0, int(24*time.Hour/startGrid))

	// Each constant-offset segment maps wall-clock starts to distinct instants.
	// A skipped minute maps to no segment; a repeated minute can map to two.
	for instant := date.Add(-maxUTCOffset); instant.Before(searchEnd); {
		local := instant.In(location)
		_, offsetSeconds := local.Zone()
		offset := time.Duration(offsetSeconds) * time.Second
		end := zoneSegmentEnd(local, searchEnd)
		for wall := date; wall.Before(nextDate); wall = wall.Add(startGrid) {
			start := wall.Add(-offset)
			if !start.Before(instant) && start.Before(end) {
				slots = append(slots, Slot{StartsAt: start, EndsAt: start.Add(duration)})
			}
		}
		instant = end
	}
	return slots
}

func calculateSlots(candidates []Slot, periods []schedule.Period, blocks []Slot, location *time.Location) []Slot {
	slots := make([]Slot, 0, len(candidates))
	if len(periods) == 0 || len(candidates) == 0 {
		return slots
	}
	coverage := workCoverage(periods)

	// Both start and end progress in instant order for one service duration.
	blocks = slices.Clone(blocks)
	slices.SortFunc(blocks, func(left, right Slot) int { return left.StartsAt.Compare(right.StartsAt) })
	for _, candidate := range candidates {
		for len(blocks) > 0 && !blocks[0].EndsAt.After(candidate.StartsAt) {
			blocks = blocks[1:]
		}
		if len(blocks) > 0 && blocks[0].StartsAt.Before(candidate.EndsAt) {
			continue
		}
		if coverage.covers(candidate, location) {
			slots = append(slots, candidate)
		}
	}
	return slots
}

// Each entry is the exclusive end minute of continuous work, or zero if off.
type workWeek [7][minutesInDay]int16

func workCoverage(periods []schedule.Period) *workWeek {
	week := new(workWeek)
	for _, period := range periods {
		for minute := period.StartMinute; minute < period.EndMinute; minute++ {
			week[period.Weekday-1][minute] = period.EndMinute
		}
	}
	for weekday := range week {
		day := &week[weekday]
		for minute := len(day) - 2; minute >= 0; minute-- {
			if day[minute] != 0 && day[minute+1] != 0 {
				day[minute] = day[minute+1]
			}
		}
	}
	return week
}

func (week *workWeek) covers(slot Slot, location *time.Location) bool {
	for instant := slot.StartsAt; instant.Before(slot.EndsAt); {
		local := instant.In(location)
		minute := local.Hour()*60 + local.Minute()
		endMinute := int(week[isoWeekday(local)-1][minute])
		if endMinute == 0 {
			return false
		}
		workEnd := instant.Add(time.Duration(endMinute-minute)*time.Minute - time.Duration(local.Second())*time.Second)
		instant = zoneSegmentEnd(local, earlier(workEnd, slot.EndsAt))
	}
	return true
}

func isoWeekday(date time.Time) int16 {
	return int16((date.Weekday()+6)%7 + 1)
}

func zoneSegmentEnd(local, limit time.Time) time.Time {
	_, end := local.ZoneBounds()
	if end.IsZero() {
		return limit
	}
	if !end.After(local) {
		// Go's extrapolated zone bounds can end on day 365 of a leap year.
		// The final offset lasts to the next UTC year in that case.
		end = time.Date(local.UTC().Year()+1, time.January, 1, 0, 0, 0, 0, time.UTC)
	}
	return earlier(end, limit)
}

func earlier(left, right time.Time) time.Time {
	if left.Before(right) {
		return left
	}
	return right
}
