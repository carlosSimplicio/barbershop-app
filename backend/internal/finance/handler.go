package finance

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/platform/httpserver"
	"barbershop-app/backend/internal/platform/pagination"
	api "barbershop-app/backend/openapi/generated"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapiTypes "github.com/oapi-codegen/runtime/types"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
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
	startDate, ok := readRecordDate(httpContext, values, "start_date")
	if !ok {
		return
	}
	endDate, ok := readRecordDate(httpContext, values, "end_date")
	if !ok {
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
		TimeZone: page.TimeZone,
		Summary: api.ServiceRecordsSummary{
			CompletedCount: page.Summary.CompletedCount, RevenueCents: page.Summary.RevenueCents,
			CommissionCents: page.Summary.CommissionCents, AverageTicketCents: page.Summary.AverageTicketCents,
		},
		ServiceRecords: records, Limit: query.Limit, Offset: page.Offset, HasMore: page.HasMore,
	})
}

func readRecordDate(httpContext *gin.Context, values url.Values, field string) (*time.Time, bool) {
	dates, present := values[field]
	if !present {
		return nil, true
	}
	if len(dates) == 1 {
		date, err := time.Parse(time.DateOnly, dates[0])
		if err == nil && date.Format(time.DateOnly) == dates[0] {
			return &date, true
		}
	}
	writeFieldError(httpContext, field, "invalid_date", "Informe uma única data válida no formato AAAA-MM-DD.")
	return nil, false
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
	switch {
	case errors.Is(err, errForbidden):
		writeError(httpContext, http.StatusForbidden, "forbidden", "Você não pode consultar estes atendimentos.")
	case errors.Is(err, errStartDateRequired):
		writeFieldError(httpContext, "start_date", "required", "Informe a data inicial do período.")
	case errors.Is(err, errEndDateRequired):
		writeFieldError(httpContext, "end_date", "required", "Informe a data final do período.")
	case errors.Is(err, errPeriodOrder):
		writeFieldError(httpContext, "end_date", "invalid_period", "Informe uma data final igual ou posterior à inicial.")
	case errors.Is(err, errPeriodTooLong):
		writeFieldError(httpContext, "end_date", "period_too_long", fmt.Sprintf("Informe um período de até %d dias.", MaxPeriodDays))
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
