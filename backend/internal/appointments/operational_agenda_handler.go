package appointments

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/entitlements"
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
	if parameters.AppointmentId != nil {
		if parameters.Offset != nil {
			writeAgendaFieldError(httpContext, "offset", "conflicting_parameters", "Informe o agendamento ou o deslocamento.")
			return
		}
		query.AppointmentID = uuid.NullUUID{UUID: *parameters.AppointmentId, Valid: true}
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
		items = append(items, agendaAppointmentResponse(item))
	}
	walkIns := make([]api.WalkIn, 0, len(page.WalkIns))
	for _, item := range page.WalkIns {
		walkIns = append(walkIns, walkInResponse(item))
	}
	httpContext.JSON(http.StatusOK, api.OperationalAgendaResponse{
		Date: openapiTypes.Date{Time: page.Date}, TimeZone: page.TimeZone, AsOf: page.AsOf, Appointments: items, WalkIns: walkIns,
		Limit: query.Limit, Offset: page.Offset, HasMore: page.HasMore, CanWrite: page.CanWrite,
	})
}

func agendaAppointmentResponse(item agendaAppointment) api.OperationalAgendaAppointment {
	response := api.OperationalAgendaAppointment{
		Id: item.ID, ProfessionalId: item.ProfessionalID, ServiceId: item.ServiceID,
		ProfessionalName: item.ProfessionalName, ServiceName: item.ServiceName, ClientName: item.ClientName,
		StartsAt: item.StartsAt, EndsAt: item.EndsAt, State: api.OperationalAgendaAppointmentState(item.State),
		Version: strconv.FormatInt(item.Version, 10), PriceCents: item.PriceCents,
	}
	if item.Completion != nil {
		completion := agendaCompletionResponse(*item.Completion)
		response.Completion = &completion
	}
	return response
}

func agendaCompletionResponse(completion agendaCompletion) api.OperationalAgendaCompletion {
	response := api.OperationalAgendaCompletion{
		ChargedAmountCents:    completion.ChargedAmountCents,
		CommissionAmountCents: completion.CommissionAmountCents,
		CompletedAt:           completion.CompletedAt,
		VoidedAt:              completion.VoidedAt,
	}
	if completion.PaymentMethod != "" {
		method := api.OperationalAgendaPaymentMethod(completion.PaymentMethod)
		response.PaymentMethod = &method
	}
	return response
}

func (handler *AgendaHandler) PostAppointment(httpContext *gin.Context) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	input, err := readAppointmentInput(httpContext)
	if err != nil {
		writeAppointmentRequestError(httpContext, err)
		return
	}
	result, err := handler.service.create(httpContext.Request.Context(), principal, input)
	if err != nil {
		writeCreationError(httpContext, err)
		return
	}
	writeOperationalBooking(httpContext, http.StatusCreated, result)
}

func writeOperationalBooking(httpContext *gin.Context, status int, result agendaBookingConfirmation) {
	httpContext.JSON(status, api.OperationalBookingConfirmation{
		Appointment: agendaAppointmentResponse(result.Appointment), TimeZone: result.TimeZone,
		Terms: api.PublicAppointmentTerms{PriceCents: result.Terms.PriceCents, DurationMinutes: result.Terms.DurationMinutes},
	})
}

func (handler *AgendaHandler) PostRescheduling(httpContext *gin.Context, appointmentID uuid.UUID) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	input, err := readAgendaReschedulingInput(httpContext, appointmentID)
	if err != nil {
		writeReschedulingError(httpContext, err)
		return
	}
	result, err := handler.service.reschedule(httpContext.Request.Context(), principal, input)
	switch {
	case err == nil:
		writeOperationalBooking(httpContext, http.StatusOK, result)
	case errors.Is(err, entitlements.ErrReadOnly):
		writeError(httpContext, http.StatusForbidden, "read_only", "O estabelecimento está em modo somente leitura.")
	case errors.Is(err, errAgendaForbidden), errors.Is(err, errAgendaAppointmentNotFound), errors.Is(err, errAgendaPairNotFound),
		errors.Is(err, errReschedulingVersionChanged), errors.Is(err, errAgendaStalePrincipal):
		writeAgendaError(httpContext, err)
	default:
		writeReschedulingError(httpContext, err)
	}
}

func readAgendaReschedulingInput(httpContext *gin.Context, appointmentID uuid.UUID) (ReschedulingInput, error) {
	if appointmentID == uuid.Nil {
		return ReschedulingInput{}, errInvalidReschedulingRequest
	}
	fields, err := readReschedulingFields(httpContext, reschedulingConfirmationFieldCount-reschedulingReservationFieldCount)
	if err != nil {
		return ReschedulingInput{}, err
	}
	destination, err := readReschedulingTarget(fields, ReschedulingReservationInput{AppointmentID: appointmentID})
	if err != nil {
		return ReschedulingInput{}, err
	}
	return readReschedulingConfirmationFields(fields, destination)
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

func (handler *AgendaHandler) GetAvailability(httpContext *gin.Context, parameters api.GetOperationalAvailabilityParams) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	input := agendaAvailabilityQuery{
		Date: parameters.Date.Time, ServiceID: parameters.ServiceId, ProfessionalID: parameters.ProfessionalId,
	}
	if parameters.AppointmentId != nil || parameters.Version != nil {
		if parameters.AppointmentId == nil {
			writeAgendaFieldError(httpContext, "appointment_id", "required", "Informe o agendamento que será alterado.")
			return
		}
		if parameters.Version == nil {
			writeAgendaFieldError(httpContext, "version", "required", "Informe a versão do agendamento.")
			return
		}
		version, valid := parseAppointmentVersionString(*parameters.Version)
		if !valid {
			writeAgendaFieldError(httpContext, "version", "invalid_version", "Consulte a versão atual do agendamento.")
			return
		}
		input.Origin = &agendaAppointmentReference{ID: *parameters.AppointmentId, Version: version}
	}
	result, err := handler.service.availability(httpContext.Request.Context(), principal, input)
	if err != nil {
		writeAgendaError(httpContext, err)
		return
	}
	slots := make([]api.PublicAvailabilitySlot, 0, len(result.Day.Slots))
	for _, slot := range result.Day.Slots {
		slots = append(slots, api.PublicAvailabilitySlot{StartsAt: slot.StartsAt.UTC(), EndsAt: slot.EndsAt.UTC()})
	}
	httpContext.JSON(http.StatusOK, api.PublicReschedulingAvailabilityResponse{
		Date: parameters.Date, TimeZone: result.Day.TimeZone, Slots: slots,
		Terms: api.PublicAppointmentTerms{PriceCents: result.Terms.PriceCents, DurationMinutes: result.Terms.DurationMinutes},
	})
}

func writeAgendaError(httpContext *gin.Context, err error) {
	switch {
	case errors.Is(err, errAgendaForbidden):
		writeError(httpContext, http.StatusForbidden, "forbidden", "Você não pode consultar esta agenda.")
	case errors.Is(err, errAgendaStalePrincipal):
		writeError(httpContext, http.StatusUnauthorized, "authentication_required", "Entre novamente para continuar.")
	case errors.Is(err, entitlements.ErrReadOnly):
		writeError(httpContext, http.StatusForbidden, "read_only", "O estabelecimento está em modo somente leitura.")
	case errors.Is(err, errAgendaInvalidLimit):
		writeAgendaFieldError(httpContext, "limit", "invalid_limit", fmt.Sprintf("Informe um limite entre %d e %d.", pagination.MinLimit, pagination.MaxLimit))
	case errors.Is(err, errAgendaInvalidOffset):
		writeAgendaFieldError(httpContext, "offset", "invalid_offset", "Informe um deslocamento válido.")
	case errors.Is(err, errAgendaPairNotFound):
		writeError(httpContext, http.StatusNotFound, "offering_not_found", "Serviço indisponível para este profissional.")
	case errors.Is(err, errAgendaAppointmentNotFound):
		writeError(httpContext, http.StatusNotFound, "appointment_not_found", "Agendamento não encontrado.")
	case errors.Is(err, errReschedulingVersionChanged):
		writeError(httpContext, http.StatusConflict, "appointment_changed", "Consulte a versão atual do agendamento e tente novamente.")
	case errors.Is(err, errAgendaAppointmentNotStarted):
		writeError(httpContext, http.StatusConflict, "appointment_not_started", "Aguarde o horário de início do agendamento.")
	case errors.Is(err, errAgendaInvalidAmount):
		writeAgendaFieldError(httpContext, "charged_amount_cents", "invalid_amount", fmt.Sprintf("Informe um valor de R$ 0,00 a R$ %d.%03d,%02d.",
			MaxChargedAmountCents/100_000, MaxChargedAmountCents/100%1000, MaxChargedAmountCents%100))
	case errors.Is(err, errAgendaPaymentRequired):
		writeAgendaFieldError(httpContext, "payment_method", "invalid_payment_method", "Selecione uma forma de pagamento disponível.")
	case errors.Is(err, errAgendaPaymentNotAllowed):
		writeAgendaFieldError(httpContext, "payment_method", "invalid_payment_method", "Atendimentos gratuitos não possuem forma de pagamento.")
	case errors.Is(err, ErrSlotUnavailable):
		writeError(httpContext, http.StatusConflict, "slot_unavailable", "O horário original não está disponível para restauração.")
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
