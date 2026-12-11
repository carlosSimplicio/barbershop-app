package offerings

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/platform/httpserver"
	"barbershop-app/backend/internal/platform/pagination"
	"barbershop-app/backend/internal/professionals"
	api "barbershop-app/backend/openapi/generated"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type Handler struct{ service *Service }

func NewHandler(service *Service) *Handler { return &Handler{service: service} }
func (handler *Handler) GetProfessionalServices(httpContext *gin.Context, professionalID uuid.UUID, parameters api.GetProfessionalServicesParams) {
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	limit, offset := int64(pagination.DefaultLimit), int64(pagination.DefaultOffset)
	if parameters.Limit != nil {
		limit = int64(*parameters.Limit)
	}
	if parameters.Offset != nil {
		offset = int64(*parameters.Offset)
	}
	result, err := handler.service.List(httpContext.Request.Context(), principal, professionalID.String(), limit, offset)
	if err != nil {
		writeError(httpContext, err)
		return
	}
	httpContext.JSON(http.StatusOK, result)
}
func writeError(httpContext *gin.Context, err error) {
	status, code, message := http.StatusInternalServerError, "internal_error", "Não foi possível concluir a operação."
	switch {
	case errors.Is(err, professionals.ErrInvalidCommission):
		professionals.WriteCommissionValidationError(httpContext)
		return
	case errors.Is(err, ErrInvalidRequest):
		status, code, message = http.StatusBadRequest, "invalid_request", "Verifique os dados informados."
	case errors.Is(err, ErrForbidden):
		status, code, message = http.StatusForbidden, "forbidden", "Você não pode administrar os serviços deste profissional."
	case errors.Is(err, ErrNotFound):
		status, code, message = http.StatusNotFound, "not_found", "Profissional ou serviço não encontrado."
	case errors.Is(err, entitlements.ErrReadOnly):
		status, code, message = http.StatusForbidden, "read_only", "O estabelecimento está em modo somente leitura."
	case errors.Is(err, ErrInvalidLimit), errors.Is(err, ErrInvalidOffset):
		field, fieldCode, fieldMessage := "limit", "invalid_limit", fmt.Sprintf("Informe um limite entre %d e %d.", pagination.MinLimit, pagination.MaxLimit)
		if errors.Is(err, ErrInvalidOffset) {
			field, fieldCode, fieldMessage = "offset", "invalid_offset", "Informe um deslocamento válido."
		}
		fields := []api.FieldError{{Field: field, Code: fieldCode, Message: fieldMessage}}
		httpContext.JSON(http.StatusBadRequest, api.ErrorResponse{Code: "validation_failed", Message: "Verifique os campos informados.", RequestId: httpserver.RequestID(httpContext), Fields: &fields})
		return
	default:
		slog.Error("professional_services_operation_failed", "request_id", httpserver.RequestID(httpContext))
	}
	httpContext.JSON(status, api.ErrorResponse{Code: code, Message: message, RequestId: httpserver.RequestID(httpContext)})
}

func decodeAssociationRequest(httpContext *gin.Context) (*bool, error) {
	// Decode keys first because struct decoding also accepts case-insensitive names,
	// while the OpenAPI contract requires exactly "associated" and no extra fields.
	var input map[string]json.RawMessage
	if err := httpserver.DecodeJSONRequest(httpContext, &input, professionals.MaxRequestBytes); err != nil || len(input) != 1 {
		return nil, ErrInvalidRequest
	}
	var associated *bool
	if err := json.Unmarshal(input["associated"], &associated); err != nil || associated == nil {
		return nil, ErrInvalidRequest
	}
	return associated, nil
}
func (handler *Handler) PutProfessionalService(httpContext *gin.Context, professionalID, offeringID uuid.UUID) {
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	associated, err := decodeAssociationRequest(httpContext)
	if err != nil {
		writeError(httpContext, err)
		return
	}
	record, err := handler.service.Set(httpContext.Request.Context(), principal, professionalID.String(), offeringID.String(), associated)
	if err != nil {
		writeError(httpContext, err)
		return
	}
	httpContext.JSON(http.StatusOK, record)
}

func (handler *Handler) GetProfessionalServiceCommission(httpContext *gin.Context, professionalID, offeringID uuid.UUID) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	result, err := handler.service.GetCommission(httpContext.Request.Context(), principal, professionalID.String(), offeringID.String())
	if err != nil {
		writeError(httpContext, err)
		return
	}
	httpContext.JSON(http.StatusOK, result)
}

func (handler *Handler) PutProfessionalServiceCommission(httpContext *gin.Context, professionalID, offeringID uuid.UUID) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	rule, err := professionals.DecodeCommissionRequest(httpContext)
	if err != nil {
		writeError(httpContext, err)
		return
	}
	result, err := handler.service.SetCommission(httpContext.Request.Context(), principal, professionalID.String(), offeringID.String(), rule)
	if err != nil {
		writeError(httpContext, err)
		return
	}
	httpContext.JSON(http.StatusOK, result)
}
