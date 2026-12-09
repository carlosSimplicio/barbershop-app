package appointments

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/establishment"
	"barbershop-app/backend/internal/platform/httpserver"
	api "barbershop-app/backend/openapi/generated"

	"github.com/gin-gonic/gin"
)

type bookingOptionsFinder interface {
	Options(context.Context, string) (BookingOptions, error)
}

type Handler struct {
	options               bookingOptionsFinder
	creation              appointmentCreator
	lookup                appointmentLookupFinder
	cancellation          appointmentCanceler
	rescheduling          *ReschedulingService
	runAvailabilityLookup func(context.Context, func(context.Context) error) error
}

func NewHandler(options bookingOptionsFinder, creation appointmentCreator, lookup appointmentLookupFinder, cancellation appointmentCanceler, rescheduling *ReschedulingService, runAvailabilityLookup func(context.Context, func(context.Context) error) error) *Handler {
	return &Handler{options: options, creation: creation, lookup: lookup, cancellation: cancellation, rescheduling: rescheduling, runAvailabilityLookup: runAvailabilityLookup}
}

func (handler *Handler) GetOptions(httpContext *gin.Context, slug string) {
	options, err := handler.options.Options(httpContext.Request.Context(), slug)
	if err != nil {
		writeOptionsError(httpContext, err)
		return
	}
	httpContext.JSON(http.StatusOK, bookingOptionsResponse(options))
}

func bookingOptionsResponse(options BookingOptions) api.PublicBookingOptionsResponse {
	services := make([]api.PublicBookableService, 0, len(options.Services))
	for _, service := range options.Services {
		professionals := make([]api.PublicBookableProfessional, 0, len(service.Professionals))
		for _, professional := range service.Professionals {
			professionals = append(professionals, api.PublicBookableProfessional{Id: professional.ID, Name: professional.Name})
		}
		services = append(services, api.PublicBookableService{
			Id: service.ID, Name: service.Name, PriceCents: service.PriceCents, DurationMinutes: service.DurationMinutes, Professionals: professionals,
		})
	}
	return api.PublicBookingOptionsResponse{TimeZone: options.TimeZone, Services: services}
}

func writeOptionsError(httpContext *gin.Context, err error) {
	switch {
	case errors.Is(err, establishment.ErrPublicEstablishmentNotFound):
		writeError(httpContext, http.StatusNotFound, "not_found", "Estabelecimento não encontrado.")
	case errors.Is(err, entitlements.ErrScheduleUnavailable):
		writeError(httpContext, http.StatusForbidden, "schedule_unavailable", "A agenda deste estabelecimento está indisponível.")
	default:
		slog.Error("public_booking_options_failed", "request_id", httpserver.RequestID(httpContext))
		writeError(httpContext, http.StatusInternalServerError, "internal_error", "Não foi possível consultar as opções de agendamento.")
	}
}

func writeError(httpContext *gin.Context, status int, code, message string) {
	httpContext.JSON(status, api.ErrorResponse{Code: code, Message: message, RequestId: httpserver.RequestID(httpContext)})
}
