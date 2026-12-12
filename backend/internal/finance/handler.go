package finance

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/platform/httpserver"
	"barbershop-app/backend/internal/platform/pagination"
	api "barbershop-app/backend/openapi/generated"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapiTypes "github.com/oapi-codegen/runtime/types"
)

type Handler struct {
	service   *Service
	dashboard *DashboardService
}

func NewHandler(service *Service, dashboard *DashboardService) *Handler {
	return &Handler{service: service, dashboard: dashboard}
}

func (handler *Handler) GetServiceRecords(httpContext *gin.Context, parameters api.GetServiceRecordsParams) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	values, err := url.ParseQuery(httpContext.Request.URL.RawQuery)
	if err != nil {
		httpserver.WriteQueryValidationError(httpContext, http.StatusBadRequest)
		return
	}
	startDate, err := ReadPeriodDate(values, "start_date")
	if err != nil {
		writeRecordsError(httpContext, err)
		return
	}
	endDate, err := ReadPeriodDate(values, "end_date")
	if err != nil {
		writeRecordsError(httpContext, err)
		return
	}
	query := RecordsQuery{
		StartDate: startDate, EndDate: endDate,
		Limit: pagination.DefaultLimit, Offset: pagination.DefaultOffset,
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
	page, err := handler.service.ListRecords(httpContext.Request.Context(), principal, query)
	if err != nil {
		writeRecordsError(httpContext, err)
		return
	}
	records := make([]api.ServiceRecord, 0, len(page.Records))
	for _, record := range page.Records {
		records = append(records, recordResponse(record))
	}
	httpContext.JSON(http.StatusOK, api.ServiceRecordsResponse{
		StartDate: openapiTypes.Date{Time: page.Period.Start}, EndDate: openapiTypes.Date{Time: page.Period.End},
		TimeZone:       page.TimeZone,
		Summary:        summaryResponse(page.Summary),
		ServiceRecords: records, Limit: query.Limit, Offset: page.Offset, HasMore: page.HasMore,
	})
}

func summaryResponse(summary Summary) api.ServiceRecordsSummary {
	return api.ServiceRecordsSummary{
		CompletedCount: summary.CompletedCount, RevenueCents: summary.RevenueCents,
		CommissionCents: summary.CommissionCents, AverageTicketCents: summary.AverageTicketCents,
	}
}

func recordResponse(record Record) api.ServiceRecord {
	response := api.ServiceRecord{
		Id: record.ID, ProfessionalId: record.ProfessionalID, ProfessionalName: record.ProfessionalName,
		ServiceId: record.ServiceID, ServiceName: record.ServiceName,
		OccurredAt: record.OccurredAt, CompletedAt: record.CompletedAt,
		ChargedAmountCents: record.ChargedAmountCents, CommissionAmountCents: record.CommissionAmountCents,
		VoidedAt: record.VoidedAt,
	}
	if record.AppointmentID.Valid {
		appointmentID := record.AppointmentID.UUID
		response.AppointmentId = &appointmentID
	}
	if record.ClientName != "" {
		clientName := record.ClientName
		response.ClientName = &clientName
	}
	if record.PaymentMethod != "" {
		method := api.OperationalAgendaPaymentMethod(record.PaymentMethod)
		response.PaymentMethod = &method
	}
	return response
}

func writeRecordsError(httpContext *gin.Context, err error) {
	var refusal *PeriodError
	switch {
	case errors.Is(err, errForbidden):
		writeError(httpContext, http.StatusForbidden, "forbidden", "Você não pode consultar estes atendimentos.")
	case errors.As(err, &refusal):
		writeFieldError(httpContext, refusal.Field, refusal.Code, refusal.Message)
	case errors.Is(err, errInvalidLimit):
		writeFieldError(httpContext, "limit", "invalid_limit", fmt.Sprintf("Informe um limite entre %d e %d.", pagination.MinLimit, pagination.MaxLimit))
	case errors.Is(err, errInvalidOffset):
		writeFieldError(httpContext, "offset", "invalid_offset", "Informe um deslocamento válido.")
	default:
		slog.Error("financial_records_query_failed", "request_id", httpserver.RequestID(httpContext))
		writeError(httpContext, http.StatusInternalServerError, "internal_error", "Não foi possível consultar os atendimentos.")
	}
}

func writeError(httpContext *gin.Context, status int, code, message string) {
	httpContext.JSON(status, api.ErrorResponse{Code: code, Message: message, RequestId: httpserver.RequestID(httpContext)})
}

func writeFieldError(httpContext *gin.Context, field, code, message string) {
	fields := []api.FieldError{{Field: field, Code: code, Message: message}}
	httpContext.JSON(http.StatusBadRequest, api.ErrorResponse{
		Code: "validation_failed", Message: "Verifique os campos informados.", RequestId: httpserver.RequestID(httpContext), Fields: &fields,
	})
}
