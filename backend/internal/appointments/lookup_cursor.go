package appointments

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"time"

	"github.com/google/uuid"
)

const (
	lookupCursorDomain = "public-appointment-lookup:cursor:v1"
	lookupPositionSize = 8 + len(uuid.UUID{})
	lookupCursorSize   = lookupPositionSize + sha256.Size
)

var lookupCursorEncoding = base64.RawURLEncoding.Strict()

func (service *LookupService) encodeLookupCursor(slug, normalizedPhone string, position lookupPosition) string {
	raw := make([]byte, lookupPositionSize, lookupCursorSize)
	binary.BigEndian.PutUint64(raw, uint64(position.startsAt.UnixMicro()))
	copy(raw[8:], position.id[:])
	return lookupCursorEncoding.EncodeToString(append(raw, service.lookupCursorSignature(slug, normalizedPhone, raw)...))
}

func (service *LookupService) decodeLookupCursor(slug, normalizedPhone, cursor string) (lookupPosition, error) {
	if cursor == "" {
		return lookupPosition{}, nil
	}
	if len(cursor) != lookupCursorEncoding.EncodedLen(lookupCursorSize) {
		return lookupPosition{}, errInvalidLookupRequest
	}
	raw, err := lookupCursorEncoding.DecodeString(cursor)
	if err != nil || len(raw) != lookupCursorSize {
		return lookupPosition{}, errInvalidLookupRequest
	}
	position, signature := raw[:lookupPositionSize], raw[lookupPositionSize:]
	if !hmac.Equal(signature, service.lookupCursorSignature(slug, normalizedPhone, position)) {
		return lookupPosition{}, errInvalidLookupRequest
	}
	return lookupPosition{
		startsAt: time.UnixMicro(int64(binary.BigEndian.Uint64(position))).UTC(),
		id:       uuid.UUID(position[8:]),
	}, nil
}

func (service *LookupService) lookupCursorSignature(slug, normalizedPhone string, position []byte) []byte {
	// The phone and slug bind pagination to the original lookup without becoming cursor fields.
	return service.keys.Key(lookupCursorDomain, slug+"\x00"+normalizedPhone+"\x00"+string(position))
}
