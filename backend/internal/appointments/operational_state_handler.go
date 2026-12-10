package appointments

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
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
	reason := readAgendaStateReason(fields["reason"])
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

func (handler *AgendaHandler) PostStateCorrection(httpContext *gin.Context, id uuid.UUID) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	fields, reference, err := readAgendaStateFields(httpContext, id, 3)
	if err != nil {
		writeAppointmentRequestError(httpContext, err)
		return
	}
	var state string
	if json.Unmarshal(fields["target_state"], &state) != nil || (state != "scheduled" && state != "canceled" && state != "no_show") {
		writeAgendaFieldError(httpContext, "target_state", "invalid_state", "Selecione um estado disponível para correção.")
		return
	}
	reason, err := NormalizeCancellationReason(readAgendaStateReason(fields["reason"]))
	if err != nil {
		writeAgendaFieldError(httpContext, "reason", "invalid_reason", "Informe a justificativa da correção.")
		return
	}
	result, err := handler.service.changeState(httpContext.Request.Context(), principal, agendaStateChange{
		Reference: reference, State: state, Reason: &reason, Correction: true,
	})
	if err != nil {
		writeAgendaError(httpContext, err)
		return
	}
	writeOperationalBooking(httpContext, http.StatusOK, result)
}

func readAgendaStateReason(raw json.RawMessage) string {
	var reason string
	// The decoder replaces malformed UTF-8 rather than returning an error.
	if !utf8.Valid(raw) || json.Unmarshal(raw, &reason) != nil {
		return ""
	}
	return reason
}

func readAgendaStateFields(httpContext *gin.Context, id uuid.UUID, fieldCount int) (map[string]json.RawMessage, agendaAppointmentReference, error) {
	mediaType, _, err := mime.ParseMediaType(httpContext.GetHeader("Content-Type"))
	if err != nil || mediaType != "application/json" || httpContext.Request.URL.RawQuery != "" || id == uuid.Nil {
		return nil, agendaAppointmentReference{}, errInvalidAppointmentRequest
	}
	var fields map[string]json.RawMessage
	if err := httpserver.DecodeJSONRequest(httpContext, &fields, maxAppointmentBodyBytes); err != nil {
		return nil, agendaAppointmentReference{}, err
	}
	version, valid := parseAppointmentVersion(fields["version"])
	if !valid || len(fields) != fieldCount {
		return nil, agendaAppointmentReference{}, errInvalidAppointmentRequest
	}
	return fields, agendaAppointmentReference{ID: id, Version: version}, nil
}
