package appointments

import (
	"encoding/json"
	"strconv"
)

func parseAppointmentVersion(raw json.RawMessage) (int64, bool) {
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return 0, false
	}
	return parseAppointmentVersionString(value)
}

func parseAppointmentVersionString(value string) (int64, bool) {
	version, err := strconv.ParseInt(value, 10, 64)
	return version, err == nil && version >= 0 && strconv.FormatInt(version, 10) == value
}
