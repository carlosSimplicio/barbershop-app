package appointments

import (
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"strconv"

	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/establishment"
	"barbershop-app/backend/internal/platform/httpserver"
	"barbershop-app/backend/internal/platform/phone"
	"barbershop-app/backend/internal/platform/ratelimit"
	api "barbershop-app/backend/openapi/generated"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const maxReschedulingBodyBytes = 1024

var errInvalidReschedulingRequest = errors.New("invalid public rescheduling request")

func (handler *Handler) PostReschedulingOptions(httpContext *gin.Context, slug string) {
	fields, err := readReschedulingFields(httpContext, 2)
	if err != nil {
		writeReschedulingError(httpContext, err)
		return
	}
	input, err := reschedulingReservationInput(fields)
	if err != nil {
		writeReschedulingError(httpContext, err)
		return
	}
	options, err := handler.rescheduling.Options(httpContext.Request.Context(), slug, httpContext.ClientIP(), input)
	if err != nil {
		writeReschedulingError(httpContext, err)
		return
	}
	httpContext.JSON(http.StatusOK, api.PublicReschedulingOptionsResponse{
		Reservation: reschedulingReservationResponse(options.Reservation),
		Catalog:     bookingOptionsResponse(options.Catalog),
	})
}

func readReschedulingFields(httpContext *gin.Context, fieldCount int) (map[string]json.RawMessage, error) {
	mediaType, _, err := mime.ParseMediaType(httpContext.GetHeader("Content-Type"))
	if err != nil || mediaType != "application/json" || httpContext.Request.URL.RawQuery != "" {
		return nil, errInvalidReschedulingRequest
	}
	if httpContext.Request.ContentLength > maxReschedulingBodyBytes {
		return nil, &http.MaxBytesError{Limit: maxReschedulingBodyBytes}
	}
	var fields map[string]json.RawMessage
	if err := httpserver.DecodeJSONRequest(httpContext, &fields, maxReschedulingBodyBytes); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, err
		}
		return nil, errInvalidReschedulingRequest
	}
	if len(fields) != fieldCount {
		return nil, errInvalidReschedulingRequest
	}
	return fields, nil
}

func reschedulingReservationInput(fields map[string]json.RawMessage) (ReschedulingReservationInput, error) {
	var rawPhone, rawID string
	if json.Unmarshal(fields["phone"], &rawPhone) != nil || json.Unmarshal(fields["appointment_id"], &rawID) != nil {
		return ReschedulingReservationInput{}, errInvalidReschedulingRequest
	}
	normalizedPhone, ok := phone.NormalizeBrazilian(rawPhone)
	appointmentID := parseBookingID(rawID)
	if !ok || appointmentID == uuid.Nil {
		return ReschedulingReservationInput{}, errInvalidReschedulingRequest
	}
	return ReschedulingReservationInput{AppointmentID: appointmentID, NormalizedPhone: normalizedPhone}, nil
}

func reschedulingReservationResponse(reservation ReschedulingReservation) api.PublicReschedulingReservation {
	return api.PublicReschedulingReservation{
		Id: reservation.ID, Version: strconv.FormatInt(reservation.Version, 10),
		ServiceId: reservation.ServiceID, ServiceName: reservation.ServiceName,
		ProfessionalId: reservation.ProfessionalID, ProfessionalName: reservation.ProfessionalName,
		StartsAt: reservation.StartsAt, EndsAt: reservation.EndsAt,
		PriceCents: reservation.PriceCents, DurationMinutes: reservation.DurationMinutes,
	}
}

func writeReschedulingError(httpContext *gin.Context, err error) {
	var tooLarge *http.MaxBytesError
	var limited ratelimit.Error
	switch {
	case errors.As(err, &tooLarge):
		writeError(httpContext, http.StatusRequestEntityTooLarge, "request_too_large", "A solicitação excede o tamanho aceito.")
	case errors.Is(err, errInvalidReschedulingRequest):
		writeError(httpContext, http.StatusBadRequest, "validation_failed", "Confira os dados da reserva e tente novamente.")
	case errors.As(err, &limited):
		httpserver.SetRetryAfter(httpContext, limited.RetryAfter)
		writeError(httpContext, http.StatusTooManyRequests, "rate_limited", "Limite de tentativas atingido. Aguarde e tente novamente.")
	case errors.Is(err, entitlements.ErrScheduleUnavailable):
		writeError(httpContext, http.StatusForbidden, "schedule_unavailable", "A agenda deste estabelecimento está indisponível.")
	case errors.Is(err, establishment.ErrPublicEstablishmentNotFound), errors.Is(err, errReschedulingNotFound):
		writeError(httpContext, http.StatusNotFound, "not_found", "A reserva está indisponível para reagendamento.")
	case errors.Is(err, errReschedulingDeadlinePassed):
		writeError(httpContext, http.StatusConflict, "rescheduling_deadline_passed", "O prazo para reagendar esta reserva terminou.")
	default:
		slog.Error("public_rescheduling_failed", "request_id", httpserver.RequestID(httpContext))
		writeError(httpContext, http.StatusInternalServerError, "internal_error", "Não foi possível acessar o reagendamento.")
	}
}
