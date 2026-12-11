package appointments

import (
	"bytes"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"time"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/catalog"
	"barbershop-app/backend/internal/clients"
	"barbershop-app/backend/internal/establishment"
	"barbershop-app/backend/internal/platform/httpserver"
	api "barbershop-app/backend/openapi/generated"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const walkInClientFieldCount = 2

func (handler *AgendaHandler) PostWalkIn(httpContext *gin.Context) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	input, err := readWalkInInput(httpContext)
	if err != nil {
		writeWalkInError(httpContext, err)
		return
	}
	result, err := handler.service.registerWalkIn(httpContext.Request.Context(), principal, input)
	if err != nil {
		writeWalkInError(httpContext, err)
		return
	}
	writeWalkIn(httpContext, http.StatusCreated, result)
}

func readWalkInInput(httpContext *gin.Context) (walkInInput, error) {
	mediaType, _, err := mime.ParseMediaType(httpContext.GetHeader("Content-Type"))
	if err != nil || mediaType != "application/json" || httpContext.Request.URL.RawQuery != "" {
		return walkInInput{}, errInvalidAppointmentRequest
	}
	var fields map[string]json.RawMessage
	if err := httpserver.DecodeJSONRequest(httpContext, &fields, maxAppointmentBodyBytes); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return walkInInput{}, err
		}
		return walkInInput{}, errInvalidAppointmentRequest
	}
	var input walkInInput
	var operationKey, professionalID, serviceID, occurredAt string
	// Decode exact keys and reject null even for fields where zero is a valid value.
	required := []struct {
		key         string
		destination any
	}{
		{"operation_key", &operationKey}, {"professional_id", &professionalID}, {"service_id", &serviceID},
		{"occurred_at", &occurredAt}, {"time_zone", &input.TimeZone}, {"expected_price_cents", &input.ExpectedPriceCents},
	}
	expectedFields := len(required)
	for _, optional := range []string{"charged_amount_cents", "payment_method", "client"} {
		if _, informed := fields[optional]; informed {
			expectedFields++
		}
	}
	if len(fields) != expectedFields {
		return walkInInput{}, errInvalidAppointmentRequest
	}
	for _, field := range required {
		value := fields[field.key]
		if bytes.Equal(value, []byte("null")) || json.Unmarshal(value, field.destination) != nil {
			return walkInInput{}, errInvalidAppointmentRequest
		}
	}
	input.OperationKey, input.ProfessionalID, input.ServiceID = parseBookingID(operationKey), parseBookingID(professionalID), parseBookingID(serviceID)
	if input.OperationKey.Version() != 4 || input.OperationKey.Variant() != uuid.RFC4122 || input.ProfessionalID == uuid.Nil || input.ServiceID == uuid.Nil ||
		input.ExpectedPriceCents < catalog.MinPriceCents || input.ExpectedPriceCents > catalog.MaxPriceCents ||
		!establishment.IsTimeZoneValid(input.TimeZone) || !bookingInstantPattern.MatchString(occurredAt) {
		return walkInInput{}, errInvalidAppointmentRequest
	}
	if input.OccurredAt, err = time.Parse(time.RFC3339Nano, occurredAt); err != nil {
		return walkInInput{}, errInvalidAppointmentRequest
	}
	if input.PaymentMethod, input.ChargedAmountCents, err = readAgendaReceipt(fields); err != nil {
		return walkInInput{}, err
	}
	if raw, informed := fields["client"]; informed {
		if input.Client, err = readWalkInClient(raw); err != nil {
			return walkInInput{}, err
		}
	}
	return input, nil
}

func readWalkInClient(raw json.RawMessage) (*clients.Identity, error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || len(fields) != walkInClientFieldCount {
		return nil, errInvalidAppointmentRequest
	}
	identity, err := clients.NormalizeIdentity(readAgendaStateText(fields["name"]), readAgendaStateText(fields["phone"]))
	if err != nil {
		return nil, err
	}
	return &identity, nil
}

func writeWalkIn(httpContext *gin.Context, status int, result walkInConfirmation) {
	httpContext.JSON(status, api.WalkInConfirmation{WalkIn: walkInResponse(result.WalkIn), TimeZone: result.TimeZone})
}

func walkInResponse(item walkIn) api.WalkIn {
	response := api.WalkIn{
		Id: item.ID, ProfessionalId: item.ProfessionalID, ServiceId: item.ServiceID,
		ProfessionalName: item.ProfessionalName, ServiceName: item.ServiceName,
		OccurredAt: item.OccurredAt, RegisteredAt: item.RegisteredAt,
		Version: strconv.FormatInt(item.Version, 10), PriceCents: item.PriceCents,
		Completion: agendaCompletionResponse(item.Completion),
	}
	if item.ClientName != "" {
		response.ClientName = &item.ClientName
	}
	return response
}

func writeWalkInError(httpContext *gin.Context, err error) {
	var tooLarge *http.MaxBytesError
	var priceChanged walkInPriceChangedError
	switch {
	case errors.As(err, &tooLarge):
		writeAppointmentRequestError(httpContext, err)
	case errors.Is(err, errInvalidAppointmentRequest):
		writeError(httpContext, http.StatusBadRequest, "validation_failed", "Confira os dados do atendimento e tente novamente.")
	case errors.Is(err, clients.ErrInvalidName):
		writeAgendaFieldError(httpContext, "client.name", "invalid_name", "Informe o nome do cliente.")
	case errors.Is(err, clients.ErrInvalidPhone):
		writeAgendaFieldError(httpContext, "client.phone", "invalid_phone", "Informe um telefone brasileiro com DDD.")
	case errors.Is(err, errWalkInFuture):
		writeAgendaFieldError(httpContext, "occurred_at", "future_occurrence", "Informe um horário que já passou.")
	case errors.Is(err, errWalkInNotToday):
		writeAgendaFieldError(httpContext, "occurred_at", "outside_current_day", "Registre somente atendimentos de hoje.")
	case errors.Is(err, errAgendaForbidden):
		writeError(httpContext, http.StatusForbidden, "forbidden", "Você não pode registrar este atendimento.")
	case errors.Is(err, ErrBookingNotFound):
		writeError(httpContext, http.StatusNotFound, "not_found", "Serviço indisponível para este profissional.")
	case errors.Is(err, errWalkInNotFound):
		writeError(httpContext, http.StatusNotFound, "walk_in_not_found", "Atendimento não encontrado.")
	case errors.As(err, &priceChanged):
		httpContext.JSON(http.StatusConflict, api.WalkInConflictResponse{
			Code: "price_changed", Message: "O preço do serviço mudou. Confira o valor atual.", RequestId: httpserver.RequestID(httpContext),
			CurrentPriceCents: &priceChanged.CurrentPriceCents,
		})
	case errors.Is(err, ErrTimeZoneChanged):
		writeError(httpContext, http.StatusConflict, "time_zone_changed", "O fuso do estabelecimento mudou. Confira o horário do atendimento.")
	case errors.Is(err, ErrOperationConflict):
		writeError(httpContext, http.StatusConflict, "operation_conflict", "Esta tentativa já foi confirmada com outros dados.")
	default:
		writeAgendaError(httpContext, err)
	}
}
