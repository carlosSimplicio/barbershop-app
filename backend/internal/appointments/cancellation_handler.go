package appointments

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"

	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/establishment"
	"barbershop-app/backend/internal/platform/httpserver"
	"barbershop-app/backend/internal/platform/phone"
	"barbershop-app/backend/internal/platform/ratelimit"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const maxCancellationBodyBytes = 1024

var errInvalidCancellationRequest = errors.New("invalid public cancellation request")

type appointmentCanceler interface {
	Cancel(context.Context, string, string, CancellationInput) error
}

func (handler *Handler) PostCancellation(httpContext *gin.Context, slug string) {
	input, err := readCancellationInput(httpContext)
	if err == nil {
		err = handler.cancellation.Cancel(httpContext.Request.Context(), slug, httpContext.ClientIP(), input)
	}
	if err != nil {
		writeCancellationError(httpContext, err)
		return
	}
	httpContext.Status(http.StatusNoContent)
}

func readCancellationInput(httpContext *gin.Context) (CancellationInput, error) {
	mediaType, _, err := mime.ParseMediaType(httpContext.GetHeader("Content-Type"))
	if err != nil || mediaType != "application/json" || httpContext.Request.URL.RawQuery != "" {
		return CancellationInput{}, errInvalidCancellationRequest
	}
	if httpContext.Request.ContentLength > maxCancellationBodyBytes {
		return CancellationInput{}, &http.MaxBytesError{Limit: maxCancellationBodyBytes}
	}
	var fields map[string]json.RawMessage
	if err := httpserver.DecodeJSONRequest(httpContext, &fields, maxCancellationBodyBytes); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return CancellationInput{}, err
		}
		return CancellationInput{}, errInvalidCancellationRequest
	}
	var rawPhone, rawID string
	if len(fields) != 3 || json.Unmarshal(fields["phone"], &rawPhone) != nil || json.Unmarshal(fields["appointment_id"], &rawID) != nil {
		return CancellationInput{}, errInvalidCancellationRequest
	}
	normalizedPhone, ok := phone.NormalizeBrazilian(rawPhone)
	appointmentID := parseBookingID(rawID)
	version, validVersion := parseAppointmentVersion(fields["version"])
	if !ok || appointmentID == uuid.Nil || !validVersion {
		return CancellationInput{}, errInvalidCancellationRequest
	}
	return CancellationInput{AppointmentID: appointmentID, NormalizedPhone: normalizedPhone, Version: version}, nil
}

func writeCancellationError(httpContext *gin.Context, err error) {
	var tooLarge *http.MaxBytesError
	var limited ratelimit.Error
	switch {
	case errors.As(err, &tooLarge):
		writeError(httpContext, http.StatusRequestEntityTooLarge, "request_too_large", "A solicitação excede o tamanho aceito.")
	case errors.Is(err, errInvalidCancellationRequest):
		writeError(httpContext, http.StatusBadRequest, "validation_failed", "Confira os dados da reserva e tente novamente.")
	case errors.As(err, &limited):
		httpserver.SetRetryAfter(httpContext, limited.RetryAfter)
		writeError(httpContext, http.StatusTooManyRequests, "rate_limited", "Limite de tentativas atingido. Aguarde e tente novamente.")
	case errors.Is(err, entitlements.ErrScheduleUnavailable):
		writeError(httpContext, http.StatusForbidden, "schedule_unavailable", "A agenda deste estabelecimento está indisponível.")
	case errors.Is(err, establishment.ErrPublicEstablishmentNotFound), errors.Is(err, errPublicCancellationNotFound):
		writeError(httpContext, http.StatusNotFound, "not_found", "A reserva está indisponível para cancelamento.")
	case errors.Is(err, errCancellationDeadlinePassed):
		writeError(httpContext, http.StatusConflict, "cancellation_deadline_passed", "O prazo para cancelar esta reserva terminou.")
	case errors.Is(err, errCancellationVersionChanged):
		writeError(httpContext, http.StatusConflict, "appointment_changed", "A reserva mudou. Consulte seus agendamentos novamente.")
	default:
		slog.Error("public_appointment_cancellation_failed", "request_id", httpserver.RequestID(httpContext))
		writeError(httpContext, http.StatusInternalServerError, "internal_error", "Não foi possível cancelar a reserva.")
	}
}
