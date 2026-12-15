package httpserver

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
)

var errInvalidJSONObject = errors.New("expected one JSON object with distinct fields")

// DecodeJSONRequest accepts one bounded JSON document and refuses unknown fields.
// Domain handlers retain responsibility for presence, nullability and error codes.
func DecodeJSONRequest(httpContext *gin.Context, input any, maxBytes int64) error {
	decoder := json.NewDecoder(http.MaxBytesReader(httpContext.Writer, httpContext.Request.Body, maxBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(input); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return tooLarge
		}
		return errors.New("expected a single JSON document")
	}
	return nil
}

// DecodeJSONObject keeps exact key casing and prevents a duplicate from hiding an earlier value.
func DecodeJSONObject(payload []byte, fieldCount int) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	if opening, err := decoder.Token(); err != nil || opening != json.Delim('{') {
		return nil, errInvalidJSONObject
	}
	fields := make(map[string]json.RawMessage, fieldCount)
	for decoder.More() {
		token, err := decoder.Token()
		key, isKey := token.(string)
		if err != nil || !isKey || len(fields) == fieldCount {
			return nil, errInvalidJSONObject
		}
		if _, duplicate := fields[key]; duplicate {
			return nil, errInvalidJSONObject
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, errInvalidJSONObject
		}
		fields[key] = value
	}
	if closing, err := decoder.Token(); err != nil || closing != json.Delim('}') || len(fields) != fieldCount {
		return nil, errInvalidJSONObject
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errInvalidJSONObject
	}
	return fields, nil
}
