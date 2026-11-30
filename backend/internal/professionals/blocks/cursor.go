package blocks

import (
	"encoding/base64"
	"strings"
	"time"

	"github.com/google/uuid"
)

const maxCursorLength = 128

type pageCursor struct {
	instant time.Time
	blockID uuid.UUID
}

func nextCursor(view View, block Block) string {
	instant := block.StartsAt
	if view == HistoryView {
		instant = block.EndsAt
		if block.CancelledAt != nil {
			instant = *block.CancelledAt
		}
	}
	value := string(view) + "|" + instant.UTC().Format(time.RFC3339Nano) + "|" + block.ID.String()
	return base64.RawURLEncoding.EncodeToString([]byte(value))
}

func parseCursor(raw string, view View) (*pageCursor, error) {
	invalid := &fieldError{Field: "cursor", Code: "invalid_cursor", Message: "Informe um cursor válido para esta lista."}
	if len(raw) > maxCursorLength {
		return nil, invalid
	}
	value, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, invalid
	}
	parts := strings.SplitN(string(value), "|", 3)
	if len(parts) != 3 || parts[0] != string(view) {
		return nil, invalid
	}
	instant, timeErr := time.Parse(time.RFC3339Nano, parts[1])
	blockID, idErr := uuid.Parse(parts[2])
	if timeErr != nil || idErr != nil || blockID == uuid.Nil {
		return nil, invalid
	}
	return &pageCursor{instant: instant, blockID: blockID}, nil
}
