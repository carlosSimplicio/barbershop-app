package appointments

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"strconv"

	"barbershop-app/backend/internal/establishment"
	"barbershop-app/backend/internal/platform/httpserver"
	"barbershop-app/backend/internal/platform/phone"
	"barbershop-app/backend/internal/platform/ratelimit"
	api "barbershop-app/backend/openapi/generated"

	"github.com/gin-gonic/gin"
)

const maxLookupBodyBytes = 1024

type appointmentLookupFinder interface {
	Lookup(context.Context, string, string, LookupInput) (lookupPage, error)
}

func (handler *Handler) PostLookup(httpContext *gin.Context, slug string) {
	input, err := readLookupInput(httpContext)
	if err != nil {
		writeLookupError(httpContext, err)
		return
	}
	page, err := handler.lookup.Lookup(httpContext.Request.Context(), slug, httpContext.ClientIP(), input)
	if err != nil {
		writeLookupError(httpContext, err)
		return
	}
	appointments := make([]api.PublicAppointmentLookupItem, 0, len(page.appointments))
	for _, item := range page.appointments {
		appointments = append(appointments, api.PublicAppointmentLookupItem{
			Id: item.id, Version: strconv.FormatInt(item.version, 10), StartsAt: item.startsAt,
			ServiceName: item.serviceName, ProfessionalName: item.professionalName,
		})
	}
	httpContext.JSON(http.StatusOK, api.PublicAppointmentLookupResponse{
		TimeZone: page.timeZone, Appointments: appointments, NextCursor: page.nextCursor,
	})
}

func readLookupInput(httpContext *gin.Context) (LookupInput, error) {
	mediaType, _, err := mime.ParseMediaType(httpContext.GetHeader("Content-Type"))
	if err != nil || mediaType != "application/json" || httpContext.Request.URL.RawQuery != "" {
		return LookupInput{}, errInvalidLookupRequest
	}
	if httpContext.Request.ContentLength > maxLookupBodyBytes {
		return LookupInput{}, &http.MaxBytesError{Limit: maxLookupBodyBytes}
	}
	var fields map[string]json.RawMessage
	if err := httpserver.DecodeJSONRequest(httpContext, &fields, maxLookupBodyBytes); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return LookupInput{}, err
		}
		return LookupInput{}, errInvalidLookupRequest
	}

	var rawPhone string
	if json.Unmarshal(fields["phone"], &rawPhone) != nil {
		return LookupInput{}, errInvalidLookupRequest
	}
	normalizedPhone, ok := phone.NormalizeBrazilian(rawPhone)
	if !ok {
		return LookupInput{}, errInvalidLookupRequest
	}
	delete(fields, "phone")
	var cursor string
	if value, supplied := fields["cursor"]; supplied {
		if json.Unmarshal(value, &cursor) != nil || cursor == "" {
			return LookupInput{}, errInvalidLookupRequest
		}
		delete(fields, "cursor")
	}
	if len(fields) != 0 {
		return LookupInput{}, errInvalidLookupRequest
	}
	return LookupInput{NormalizedPhone: normalizedPhone, Cursor: cursor}, nil
}

func writeLookupError(httpContext *gin.Context, err error) {
	var tooLarge *http.MaxBytesError
	var limited ratelimit.Error
	switch {
	case errors.As(err, &tooLarge):
		writeError(httpContext, http.StatusRequestEntityTooLarge, "request_too_large", "A solicitação excede o tamanho aceito.")
	case errors.Is(err, errInvalidLookupRequest):
		writeError(httpContext, http.StatusBadRequest, "validation_failed", "Confira o telefone e tente consultar novamente.")
	case errors.As(err, &limited):
		httpserver.SetRetryAfter(httpContext, limited.RetryAfter)
		writeError(httpContext, http.StatusTooManyRequests, "rate_limited", "Limite de consultas atingido. Aguarde e tente novamente.")
	case errors.Is(err, establishment.ErrPublicEstablishmentNotFound):
		writeError(httpContext, http.StatusNotFound, "not_found", "Estabelecimento não encontrado.")
	default:
		slog.Error("public_appointment_lookup_failed", "request_id", httpserver.RequestID(httpContext))
		writeError(httpContext, http.StatusInternalServerError, "internal_error", "Não foi possível consultar os agendamentos.")
	}
}
