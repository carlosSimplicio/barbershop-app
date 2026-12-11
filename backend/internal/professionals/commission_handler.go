package professionals

import (
	"errors"
	"log/slog"
	"net/http"

	"barbershop-app/backend/internal/auth"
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

func writeCommissionError(httpContext *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrForbidden):
		writeError(httpContext, http.StatusForbidden, "forbidden", "Você não pode administrar a comissão deste profissional.")
	case errors.Is(err, ErrNotFound):
		writeError(httpContext, http.StatusNotFound, "professional_not_found", "Profissional não encontrado.")
	default:
		slog.Error("professional_commission_operation_failed", "request_id", httpserver.RequestID(httpContext))
		writeError(httpContext, http.StatusInternalServerError, "internal_error", "Não foi possível concluir a operação.")
	}
}
