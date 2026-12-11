package appointments

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"slices"
	"unicode/utf8"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/platform/httpserver"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (handler *AgendaHandler) PostCancellation(httpContext *gin.Context, id uuid.UUID) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	fields, reference, err := readAgendaStateFields(httpContext, id, 2)
	if err != nil {
		writeAppointmentRequestError(httpContext, err)
		return
	}
	reason := readAgendaStateText(fields["reason"])
	if reason == "" {
		writeAgendaFieldError(httpContext, "reason", "invalid_reason", "Informe a justificativa do cancelamento.")
		return
	}
	result, err := handler.service.cancel(httpContext.Request.Context(), principal, reference, reason)
	if errors.Is(err, ErrCancellationReason) {
		writeAgendaFieldError(httpContext, "reason", "invalid_reason", "Informe a justificativa do cancelamento.")
		return
	}
	if err != nil {
		writeAgendaError(httpContext, err)
		return
	}
	writeOperationalBooking(httpContext, http.StatusOK, result)
}

func (handler *AgendaHandler) PostNoShow(httpContext *gin.Context, id uuid.UUID) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	_, reference, err := readAgendaStateFields(httpContext, id, 1)
	if err != nil {
		writeAppointmentRequestError(httpContext, err)
		return
	}
	result, err := handler.service.changeState(httpContext.Request.Context(), principal, agendaStateChange{
		Reference: reference, State: "no_show",
	})
	if err != nil {
		writeAgendaError(httpContext, err)
		return
	}
	writeOperationalBooking(httpContext, http.StatusOK, result)
}

func (handler *AgendaHandler) PostCompletion(httpContext *gin.Context, id uuid.UUID) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	fields, reference, err := readAgendaStateFields(httpContext, id, 1, "payment_method", "charged_amount_cents")
	if err != nil {
		writeAppointmentRequestError(httpContext, err)
		return
	}
	method, charged, err := readAgendaReceipt(fields)
	if err != nil {
		writeAgendaError(httpContext, err)
		return
	}
	result, err := handler.service.changeState(httpContext.Request.Context(), principal, agendaStateChange{
		Reference: reference, State: "completed", PaymentMethod: method, ChargedAmountCents: charged,
	})
	if err != nil {
		writeAgendaError(httpContext, err)
		return
	}
	writeOperationalBooking(httpContext, http.StatusOK, result)
}

func (handler *AgendaHandler) PostStateCorrection(httpContext *gin.Context, id uuid.UUID) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	fields, reference, err := readAgendaStateFields(httpContext, id, 3, "payment_method", "charged_amount_cents")
	if err != nil {
		writeAppointmentRequestError(httpContext, err)
		return
	}
	var state string
	if json.Unmarshal(fields["target_state"], &state) != nil || !slices.Contains(agendaCorrectionTargets, state) {
		writeAgendaFieldError(httpContext, "target_state", "invalid_state", "Selecione um estado disponível para correção.")
		return
	}
	method, charged, err := readAgendaReceipt(fields)
	if err != nil {
		writeAgendaError(httpContext, err)
		return
	}
	if state != "completed" && (method != "" || charged != nil) {
		writeAppointmentRequestError(httpContext, errInvalidAppointmentRequest)
		return
	}
	reason, err := NormalizeCancellationReason(readAgendaStateText(fields["reason"]))
	if err != nil {
		writeAgendaFieldError(httpContext, "reason", "invalid_reason", "Informe a justificativa da correção.")
		return
	}
	result, err := handler.service.changeState(httpContext.Request.Context(), principal, agendaStateChange{
		Reference: reference, State: state, Reason: &reason, Correction: true,
		PaymentMethod: method, ChargedAmountCents: charged,
	})
	if err != nil {
		writeAgendaError(httpContext, err)
		return
	}
	writeOperationalBooking(httpContext, http.StatusOK, result)
}

// readAgendaReceipt treats only omitted fields as not informed, so null is refused.
func readAgendaReceipt(fields map[string]json.RawMessage) (string, *int64, error) {
	var method string
	if raw, informed := fields["payment_method"]; informed {
		if method = readAgendaStateText(raw); !slices.Contains(paymentMethods, method) {
			return "", nil, errAgendaPaymentRequired
		}
	}
	var charged *int64
	if raw, informed := fields["charged_amount_cents"]; informed {
		if json.Unmarshal(raw, &charged) != nil || charged == nil {
			return "", nil, errAgendaInvalidAmount
		}
	}
	return method, charged, nil
}

func (handler *AgendaHandler) PostCompletionCorrection(httpContext *gin.Context, id uuid.UUID) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	input, ok := readReceiptCorrection(httpContext, id)
	if !ok {
		return
	}
	result, err := handler.service.correctCompletion(httpContext.Request.Context(), principal, input)
	if err != nil {
		writeAgendaError(httpContext, err)
		return
	}
	writeOperationalBooking(httpContext, http.StatusOK, result)
}

func (handler *AgendaHandler) PostCompletionVoid(httpContext *gin.Context, id uuid.UUID) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	input, ok := readReceiptVoid(httpContext, id)
	if !ok {
		return
	}
	result, err := handler.service.voidCompletion(httpContext.Request.Context(), principal, input)
	if err != nil {
		writeAgendaError(httpContext, err)
		return
	}
	writeOperationalBooking(httpContext, http.StatusOK, result)
}

// readReceiptCorrection writes the refusal itself, so both kinds of record share the same contract.
func readReceiptCorrection(httpContext *gin.Context, id uuid.UUID) (agendaCompletionCorrection, bool) {
	fields, reference, err := readAgendaStateFields(httpContext, id, 3, "payment_method")
	if err != nil {
		writeAppointmentRequestError(httpContext, err)
		return agendaCompletionCorrection{}, false
	}
	method, charged, err := readAgendaReceipt(fields)
	if err != nil {
		writeAgendaError(httpContext, err)
		return agendaCompletionCorrection{}, false
	}
	reason, err := NormalizeCancellationReason(readAgendaStateText(fields["reason"]))
	if err != nil {
		writeAgendaFieldError(httpContext, "reason", "invalid_reason", "Informe a justificativa da correção.")
		return agendaCompletionCorrection{}, false
	}
	return agendaCompletionCorrection{Reference: reference, ChargedAmountCents: charged, PaymentMethod: method, Reason: reason}, true
}

func readReceiptVoid(httpContext *gin.Context, id uuid.UUID) (agendaCompletionVoid, bool) {
	fields, reference, err := readAgendaStateFields(httpContext, id, 2)
	if err != nil {
		writeAppointmentRequestError(httpContext, err)
		return agendaCompletionVoid{}, false
	}
	reason, err := NormalizeCancellationReason(readAgendaStateText(fields["reason"]))
	if err != nil {
		writeAgendaFieldError(httpContext, "reason", "invalid_reason", "Informe a justificativa da anulação.")
		return agendaCompletionVoid{}, false
	}
	return agendaCompletionVoid{Reference: reference, Reason: reason}, true
}

func readAgendaStateText(raw json.RawMessage) string {
	var text string
	// The decoder replaces malformed UTF-8 rather than returning an error.
	if !utf8.Valid(raw) || json.Unmarshal(raw, &text) != nil {
		return ""
	}
	return text
}

func readAgendaStateFields(httpContext *gin.Context, id uuid.UUID, fieldCount int, optionalFields ...string) (map[string]json.RawMessage, agendaAppointmentReference, error) {
	mediaType, _, err := mime.ParseMediaType(httpContext.GetHeader("Content-Type"))
	if err != nil || mediaType != "application/json" || httpContext.Request.URL.RawQuery != "" || id == uuid.Nil {
		return nil, agendaAppointmentReference{}, errInvalidAppointmentRequest
	}
	var fields map[string]json.RawMessage
	if err := httpserver.DecodeJSONRequest(httpContext, &fields, maxAppointmentBodyBytes); err != nil {
		return nil, agendaAppointmentReference{}, err
	}
	for _, field := range optionalFields {
		if _, informed := fields[field]; informed {
			fieldCount++
		}
	}
	version, valid := parseAppointmentVersion(fields["version"])
	if !valid || len(fields) != fieldCount {
		return nil, agendaAppointmentReference{}, errInvalidAppointmentRequest
	}
	return fields, agendaAppointmentReference{ID: id, Version: version}, nil
}
