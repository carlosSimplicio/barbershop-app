package appointments

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/platform/httpserver"
	"barbershop-app/backend/internal/platform/pagination"
	api "barbershop-app/backend/openapi/generated"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapiTypes "github.com/oapi-codegen/runtime/types"
)

type AgendaHandler struct {
	service *AgendaService
}

func NewAgendaHandler(service *AgendaService) *AgendaHandler {
	return &AgendaHandler{service: service}
}

func (handler *AgendaHandler) GetAppointments(httpContext *gin.Context, parameters api.GetAppointmentsParams) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	query := AgendaQuery{Limit: pagination.DefaultLimit, Offset: pagination.DefaultOffset}
	if parameters.Date != nil {
		query.Date = &parameters.Date.Time
	}
	if parameters.ProfessionalId != nil {
		query.ProfessionalID = uuid.NullUUID{UUID: *parameters.ProfessionalId, Valid: true}
	}
	if parameters.Limit != nil {
		query.Limit = *parameters.Limit
	}
	if parameters.Offset != nil {
		query.Offset = *parameters.Offset
	}
	page, err := handler.service.list(httpContext.Request.Context(), principal, query)
	if err != nil {
		writeAgendaError(httpContext, err)
		return
	}
	items := make([]api.OperationalAgendaAppointment, 0, len(page.Appointments))
	for _, item := range page.Appointments {
		items = append(items, api.OperationalAgendaAppointment{
			Id: item.ID, ProfessionalId: item.ProfessionalID, ServiceId: item.ServiceID,
			ProfessionalName: item.ProfessionalName, ServiceName: item.ServiceName, ClientName: item.ClientName,
			StartsAt: item.StartsAt, EndsAt: item.EndsAt, State: api.OperationalAgendaAppointmentState(item.State),
			Version: strconv.FormatInt(item.Version, 10),
		})
	}
	httpContext.JSON(http.StatusOK, api.OperationalAgendaResponse{
		Date: openapiTypes.Date{Time: page.Date}, TimeZone: page.TimeZone, Appointments: items,
		Limit: query.Limit, Offset: query.Offset, HasMore: page.HasMore, CanWrite: page.CanWrite,
	})
}

func (handler *AgendaHandler) GetOptions(httpContext *gin.Context) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	options, err := handler.service.options(httpContext.Request.Context(), principal)
	if err != nil {
		writeAgendaError(httpContext, err)
		return
	}
	httpContext.JSON(http.StatusOK, bookingOptionsResponse(options))
}

func writeAgendaError(httpContext *gin.Context, err error) {
	switch {
	case errors.Is(err, errAgendaForbidden):
		writeError(httpContext, http.StatusForbidden, "forbidden", "Você não pode consultar esta agenda.")
	case errors.Is(err, errAgendaInvalidLimit):
		writeAgendaFieldError(httpContext, "limit", "invalid_limit", fmt.Sprintf("Informe um limite entre %d e %d.", pagination.MinLimit, pagination.MaxLimit))
	case errors.Is(err, errAgendaInvalidOffset):
		writeAgendaFieldError(httpContext, "offset", "invalid_offset", "Informe um deslocamento válido.")
	default:
		slog.Error("operational_agenda_query_failed", "request_id", httpserver.RequestID(httpContext))
		writeError(httpContext, http.StatusInternalServerError, "internal_error", "Não foi possível consultar a agenda.")
	}
}

func writeAgendaFieldError(httpContext *gin.Context, field, code, message string) {
	fields := []api.FieldError{{Field: field, Code: code, Message: message}}
	httpContext.JSON(http.StatusBadRequest, api.ErrorResponse{
		Code: "validation_failed", Message: "Verifique os campos informados.", RequestId: httpserver.RequestID(httpContext), Fields: &fields,
	})
}
