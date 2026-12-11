package professionals

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/platform/httpserver"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (handler *Handler) GetProfessionalCommission(httpContext *gin.Context, professionalID uuid.UUID) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	result, err := handler.commissions.Get(httpContext.Request.Context(), principal, professionalID.String())
	if err != nil {
		writeCommissionError(httpContext, err)
		return
	}
	httpContext.JSON(http.StatusOK, result)
}

func (handler *Handler) PutProfessionalCommission(httpContext *gin.Context, professionalID uuid.UUID) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	rule, err := DecodeCommissionRequest(httpContext)
	if err != nil {
		writeCommissionError(httpContext, err)
		return
	}
	result, err := handler.commissions.Set(httpContext.Request.Context(), principal, professionalID.String(), rule)
	if err != nil {
		writeCommissionError(httpContext, err)
		return
	}
	httpContext.JSON(http.StatusOK, result)
}

func writeCommissionError(httpContext *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrForbidden):
		writeError(httpContext, http.StatusForbidden, "forbidden", "Você não pode administrar a comissão deste profissional.")
	case errors.Is(err, ErrInvalidCommission):
		WriteCommissionValidationError(httpContext)
	case errors.Is(err, entitlements.ErrReadOnly):
		writeError(httpContext, http.StatusForbidden, "read_only", "O estabelecimento está em modo somente leitura.")
	case errors.Is(err, ErrNotFound):
		writeError(httpContext, http.StatusNotFound, "professional_not_found", "Profissional não encontrado.")
	default:
		slog.Error("professional_commission_operation_failed", "request_id", httpserver.RequestID(httpContext))
		writeError(httpContext, http.StatusInternalServerError, "internal_error", "Não foi possível concluir a operação.")
	}
}

func WriteCommissionValidationError(httpContext *gin.Context) {
	writeFieldError(httpContext, http.StatusBadRequest, "commission", "invalid_commission", "Informe uma regra de comissão válida.")
}

func DecodeCommissionRequest(httpContext *gin.Context) (*CommissionRule, error) {
	// Decode exact keys and preserve a present null for writes that allow inheritance.
	var request map[string]json.RawMessage
	if err := httpserver.DecodeJSONRequest(httpContext, &request, MaxRequestBytes); err != nil ||
		len(request) != 1 || request["commission"] == nil {
		return nil, ErrInvalidCommission
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(request["commission"], &fields); err != nil {
		return nil, ErrInvalidCommission
	}
	if fields == nil {
		return nil, nil
	}
	var rule CommissionRule
	if len(fields) != 2 || json.Unmarshal(fields["type"], &rule.Type) != nil {
		return nil, ErrInvalidCommission
	}
	switch {
	case fields["rate_basis_points"] != nil:
		if err := json.Unmarshal(fields["rate_basis_points"], &rule.RateBasisPoints); err != nil {
			return nil, ErrInvalidCommission
		}
	case fields["amount_cents"] != nil:
		if err := json.Unmarshal(fields["amount_cents"], &rule.AmountCents); err != nil {
			return nil, ErrInvalidCommission
		}
	default:
		return nil, ErrInvalidCommission
	}
	return &rule, nil
}
