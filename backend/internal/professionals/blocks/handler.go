package blocks

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/platform/httpserver"
	"barbershop-app/backend/internal/platform/pagination"
	api "barbershop-app/backend/openapi/generated"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const maxRequestBytes = 8 * 1024

var errInvalidRequest = errors.New("invalid schedule block request body")

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (handler *Handler) GetProfessionalScheduleBlocks(httpContext *gin.Context, professionalID uuid.UUID, parameters api.GetProfessionalScheduleBlocksParams) {
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	input := ListInput{View: UpcomingView, Limit: pagination.DefaultLimit, Offset: pagination.DefaultOffset, Cursor: parameters.Cursor}
	if parameters.View != nil {
		input.View = View(*parameters.View)
	}
	if parameters.Limit != nil {
		input.Limit = *parameters.Limit
	}
	if parameters.Offset != nil {
		input.Offset = *parameters.Offset
	}
	page, err := handler.service.List(httpContext.Request.Context(), principal, professionalID, input)
	if err != nil {
		writeError(httpContext, err)
		return
	}
	items := make([]api.ProfessionalScheduleBlock, 0, len(page.Items))
	for _, block := range page.Items {
		items = append(items, blockResponse(block))
	}
	httpContext.Header("Cache-Control", "private, no-store")
	httpContext.JSON(http.StatusOK, api.ProfessionalScheduleBlocksResponse{
		ProfessionalId: professionalID, TimeZone: page.TimeZone, CanWrite: page.CanWrite,
		Items: items, Limit: input.Limit, Offset: input.Offset, HasMore: page.HasMore, NextCursor: page.NextCursor,
	})
}

func blockResponse(block Block) api.ProfessionalScheduleBlock {
	return api.ProfessionalScheduleBlock{
		Id: block.ID, StartsAt: block.StartsAt, EndsAt: block.EndsAt,
		Status: api.ProfessionalScheduleBlockStatus(block.Status), Reason: block.Reason,
	}
}

func (handler *Handler) PostProfessionalScheduleBlock(httpContext *gin.Context, professionalID uuid.UUID) {
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	fields, err := readBlockFields(httpContext)
	if err != nil {
		writeError(httpContext, err)
		return
	}
	var input CreateInput
	if err := readCreateFields(fields, &input); err != nil {
		writeError(httpContext, err)
		return
	}
	block, err := handler.service.Create(httpContext.Request.Context(), principal, professionalID, input)
	if err != nil {
		writeError(httpContext, err)
		return
	}
	writeBlockResponse(httpContext, http.StatusCreated, api.CreateProfessionalScheduleBlockResponse{
		Id: block.ID, StartsAt: block.StartsAt, EndsAt: block.EndsAt, Reason: block.Reason,
		Status: api.CreateProfessionalScheduleBlockResponseStatus(block.Status), OperationKey: input.OperationKey,
	})
}

func (handler *Handler) PatchProfessionalScheduleBlock(httpContext *gin.Context, professionalID, blockID uuid.UUID) {
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	fields, err := readBlockFields(httpContext)
	if err != nil {
		writeError(httpContext, err)
		return
	}
	input, err := readEditFields(fields)
	if err != nil {
		writeError(httpContext, err)
		return
	}
	block, err := handler.service.Edit(httpContext.Request.Context(), principal, professionalID, blockID, input)
	if err != nil {
		writeError(httpContext, err)
		return
	}
	writeBlockResponse(httpContext, http.StatusOK, blockResponse(block))
}

func (handler *Handler) PostProfessionalScheduleBlockCancellation(httpContext *gin.Context, professionalID, blockID uuid.UUID) {
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	// Reject even an empty JSON object so the transition has one input shape.
	if _, err := io.ReadAll(http.MaxBytesReader(httpContext.Writer, httpContext.Request.Body, 0)); err != nil {
		writeError(httpContext, errInvalidRequest)
		return
	}
	block, err := handler.service.Cancel(httpContext.Request.Context(), principal, professionalID, blockID)
	if err != nil {
		writeError(httpContext, err)
		return
	}
	writeBlockResponse(httpContext, http.StatusOK, blockResponse(block))
}

func readBlockFields(httpContext *gin.Context) (map[string]json.RawMessage, error) {
	if httpContext.Request.ContentLength > maxRequestBytes {
		return nil, &http.MaxBytesError{Limit: maxRequestBytes}
	}
	var fields map[string]json.RawMessage
	if err := httpserver.DecodeJSONRequest(httpContext, &fields, maxRequestBytes); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, tooLarge
		}
		return nil, errInvalidRequest
	}
	if fields == nil {
		return nil, errInvalidRequest
	}
	return fields, nil
}

func readCreateFields(fields map[string]json.RawMessage, input *CreateInput) error {
	// Decode keys explicitly to enforce the contract's casing and nullability.
	for key := range fields {
		switch key {
		case "time_zone", "operation_key", "starts_at", "ends_at", "reason", "impact_confirmation":
		default:
			return errInvalidRequest
		}
	}
	for _, field := range []struct {
		name  string
		value *string
	}{
		{"time_zone", &input.TimeZone}, {"starts_at", &input.StartsAt}, {"ends_at", &input.EndsAt},
	} {
		if err := readNonEmptyText(fields[field.name], field.name, field.value); err != nil {
			return err
		}
	}
	if err := json.Unmarshal(fields["operation_key"], &input.OperationKey); err != nil {
		return &fieldError{Field: "operation_key", Code: "invalid_operation_key", Message: "Informe uma chave de operação válida."}
	}
	if err := readReason(fields["reason"], &input.Reason); err != nil {
		return err
	}
	var err error
	input.Impact, err = readImpactConfirmation(fields["impact_confirmation"])
	return err
}

func readEditFields(fields map[string]json.RawMessage) (EditInput, error) {
	var input EditInput
	for name, raw := range fields {
		var value string
		switch name {
		case "starts_at", "ends_at":
			if err := readNonEmptyText(raw, name, &value); err != nil {
				return EditInput{}, err
			}
			if name == "starts_at" {
				input.StartsAt = &value
			} else {
				input.EndsAt = &value
			}
		case "reason":
			if err := readReason(raw, &value); err != nil {
				return EditInput{}, err
			}
			input.Reason = &value
		case "impact_confirmation":
			var err error
			input.Impact, err = readImpactConfirmation(raw)
			if err != nil {
				return EditInput{}, err
			}
		default:
			return EditInput{}, errInvalidRequest
		}
	}
	return input, nil
}

func readNonEmptyText(raw json.RawMessage, field string, value *string) error {
	if err := json.Unmarshal(raw, value); err != nil || *value == "" {
		return &fieldError{Field: field, Code: "invalid_value", Message: "Informe um valor válido."}
	}
	return nil
}

func readReason(raw json.RawMessage, reason *string) error {
	if raw != nil && json.Unmarshal(raw, reason) != nil {
		return &fieldError{Field: "reason", Code: "invalid_reason", Message: "Informe o motivo como texto."}
	}
	return nil
}

func writeBlockResponse(httpContext *gin.Context, status int, response any) {
	httpContext.Header("Cache-Control", "private, no-store")
	httpContext.JSON(status, response)
}

func writeError(httpContext *gin.Context, err error) {
	var impact *impactConflict
	if errors.As(err, &impact) {
		writeBlockResponse(httpContext, http.StatusConflict, api.ScheduleBlockImpactConflict{
			Code: "appointment_impact", Message: "Confira os agendamentos afetados antes de confirmar o bloqueio.", RequestId: httpserver.RequestID(httpContext),
			AffectedCount: impact.count, ImpactReference: impact.reference,
		})
		return
	}
	var validation *fieldError
	if errors.As(err, &validation) {
		fields := []api.FieldError{{Field: validation.Field, Code: validation.Code, Message: validation.Message}}
		httpContext.JSON(http.StatusBadRequest, api.ErrorResponse{
			Code: "validation_failed", Message: "Verifique os campos informados.", RequestId: httpserver.RequestID(httpContext), Fields: &fields,
		})
		return
	}
	var started *blockStartedError
	if errors.As(err, &started) {
		writeBlockResponse(httpContext, http.StatusConflict, api.ProfessionalScheduleBlockEditConflict{
			Code: "block_started", Message: "O bloqueio já começou. Preserve o horário de início.",
			RequestId: httpserver.RequestID(httpContext), CurrentStart: &started.currentStart, CurrentEnd: &started.currentEnd,
		})
		return
	}
	var changed *blockChangedError
	if errors.As(err, &changed) {
		current := blockResponse(changed.current)
		writeBlockResponse(httpContext, http.StatusConflict, api.ProfessionalScheduleBlockEditConflict{
			Code: "block_changed", Message: "O bloqueio mudou. Confira os dados atuais antes de editar novamente.",
			RequestId: httpserver.RequestID(httpContext), CurrentBlock: &current,
		})
		return
	}
	status, code, message := http.StatusInternalServerError, "internal_error", "Não foi possível concluir a operação."
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		status, code, message = http.StatusRequestEntityTooLarge, "request_too_large", "O bloqueio excede o tamanho permitido."
	case errors.Is(err, errInvalidRequest):
		status, code, message = http.StatusBadRequest, "invalid_request", "Verifique os dados do bloqueio."
	case errors.Is(err, ErrStalePrincipal):
		status, code, message = http.StatusUnauthorized, "authentication_required", "Entre novamente para continuar."
	case errors.Is(err, entitlements.ErrReadOnly):
		status, code, message = http.StatusForbidden, "read_only", "O estabelecimento está em modo somente leitura."
	case errors.Is(err, ErrTimeZoneChanged):
		status, code, message = http.StatusConflict, "time_zone_changed", "O fuso do estabelecimento mudou. Atualize a lista e tente novamente."
	case errors.Is(err, ErrBlockReadOnly):
		status, code, message = http.StatusConflict, "block_read_only", "Este bloqueio está disponível somente para consulta."
	case errors.Is(err, ErrNotFound):
		status, code, message = http.StatusNotFound, "not_found", "Recurso não encontrado."
	default:
		slog.Error("professional_schedule_blocks_operation_failed", "request_id", httpserver.RequestID(httpContext))
	}
	httpContext.JSON(status, api.ErrorResponse{Code: code, Message: message, RequestId: httpserver.RequestID(httpContext)})
}
