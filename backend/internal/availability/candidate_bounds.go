package availability

import "time"

func candidateWeekdays(candidates []Slot, location *time.Location) []int16 {
	var present [7]bool
	for _, candidate := range candidates {
		for instant := candidate.StartsAt; instant.Before(candidate.EndsAt); {
			local := instant.In(location)
			present[isoWeekday(local)-1] = true

			// Project midnight using this segment's offset. If that offset
			// changes first, resume with the civil date at the transition.
			_, offset := local.Zone()
			midnight := civilDate(local).AddDate(0, 0, 1).Add(-time.Duration(offset) * time.Second)
			instant = zoneSegmentEnd(local, earlier(midnight, candidate.EndsAt))
		}
	}
	weekdays := make([]int16, 0, len(present))
	for index, needed := range present {
		if needed {
			weekdays = append(weekdays, int16(index+1))
		}
	}
	return weekdays
}

func fitsRFC3339(instant time.Time) bool {
	year := instant.UTC().Year()
	return year >= 0 && year <= 9999
}
