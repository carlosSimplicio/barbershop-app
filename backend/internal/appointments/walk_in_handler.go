package appointments

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strconv"
	"time"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/catalog"
	"barbershop-app/backend/internal/clients"
	"barbershop-app/backend/internal/establishment"
	"barbershop-app/backend/internal/platform/httpserver"
	"barbershop-app/backend/internal/platform/pagination"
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
	case errors.Is(err, errWalkInTooOld):
		writeAgendaFieldError(httpContext, "occurred_at", "outside_allowed_days", "Registre somente atendimentos de hoje ou de ontem.")
	case errors.Is(err, errAgendaForbidden):
		writeError(httpContext, http.StatusForbidden, "forbidden", "Você não pode registrar este atendimento.")
	case errors.Is(err, ErrBookingNotFound):
		writeError(httpContext, http.StatusNotFound, "not_found", "Serviço indisponível para este profissional.")
	case errors.Is(err, errWalkInNotFound):
		writeError(httpContext, http.StatusNotFound, "walk_in_not_found", "Atendimento não encontrado.")
	case errors.Is(err, errWalkInChanged):
		writeError(httpContext, http.StatusConflict, "walk_in_changed", "Consulte a versão atual do atendimento e tente novamente.")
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

func (handler *AgendaHandler) PostWalkInCorrection(httpContext *gin.Context, id uuid.UUID) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	input, ok := readReceiptCorrection(httpContext, id)
	if !ok {
		return
	}
	result, err := handler.service.correctWalkIn(httpContext.Request.Context(), principal, input)
	if err != nil {
		writeWalkInError(httpContext, err)
		return
	}
	writeWalkIn(httpContext, http.StatusOK, result)
}

func (handler *AgendaHandler) PostWalkInVoid(httpContext *gin.Context, id uuid.UUID) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	input, ok := readReceiptVoid(httpContext, id)
	if !ok {
		return
	}
	result, err := handler.service.voidWalkIn(httpContext.Request.Context(), principal, input)
	if err != nil {
		writeWalkInError(httpContext, err)
		return
	}
	writeWalkIn(httpContext, http.StatusOK, result)
}

func (handler *AgendaHandler) GetWalkInHistory(httpContext *gin.Context, id uuid.UUID, parameters api.GetWalkInHistoryParams) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	limit, offset := pagination.DefaultLimit, pagination.DefaultOffset
	if parameters.Limit != nil {
		limit = *parameters.Limit
	}
	if parameters.Offset != nil {
		offset = *parameters.Offset
	}
	page, err := handler.service.walkInHistory(httpContext.Request.Context(), principal, id, limit, offset)
	if err != nil {
		writeWalkInError(httpContext, err)
		return
	}
	items := make([]api.WalkInHistoryItem, 0, len(page.Items))
	for _, item := range page.Items {
		response, err := walkInHistoryResponse(item)
		if err != nil {
			writeWalkInError(httpContext, err)
			return
		}
		items = append(items, response)
	}
	httpContext.JSON(http.StatusOK, api.WalkInHistoryResponse{
		WalkInId: id, TimeZone: page.TimeZone, Items: items, Limit: limit, Offset: offset, HasMore: page.HasMore,
	})
}

func walkInHistoryResponse(item agendaHistoryItem) (api.WalkInHistoryItem, error) {
	var result api.WalkInHistoryItem
	actor := agendaHistoryActorResponse(item)
	var err error
	switch item.Kind {
	case "walk_in_registration":
		err = result.FromWalkInRegistrationHistory(api.WalkInRegistrationHistory{
			Id: item.ID, Kind: "walk_in_registration", ChangedAt: item.ChangedAt, Actor: actor,
		})
	case "receipt_correction":
		err = result.FromOperationalAgendaReceiptCorrectionHistory(receiptCorrectionResponse(item, actor))
	case "receipt_void":
		err = result.FromOperationalAgendaReceiptVoidHistory(receiptVoidResponse(item, actor))
	default:
		err = fmt.Errorf("unexpected walk-in history kind %q", item.Kind)
	}
	return result, err
}
