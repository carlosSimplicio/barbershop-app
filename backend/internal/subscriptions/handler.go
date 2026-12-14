package subscriptions

import (
	"errors"
	"log/slog"
	"net/http"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/platform/httpserver"
	api "barbershop-app/backend/openapi/generated"

	"github.com/gin-gonic/gin"
)

type Handler struct {
	catalog *CatalogService
}

func NewHandler(catalog *CatalogService) *Handler {
	return &Handler{catalog: catalog}
}

func (handler *Handler) GetSubscriptionPlans(httpContext *gin.Context) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	options, err := handler.catalog.list(httpContext.Request.Context(), principal)
	if errors.Is(err, errForbidden) {
		writeError(httpContext, http.StatusForbidden, "forbidden", "Você não pode consultar os planos.")
		return
	}
	if err != nil {
		slog.Error("subscription_catalog_query_failed", "request_id", httpserver.RequestID(httpContext))
		writeError(httpContext, http.StatusInternalServerError, "internal_error", "Não foi possível consultar os planos.")
		return
	}
	response := api.SubscriptionCatalog{Options: make([]api.SubscriptionCatalogOption, 0, len(options))}
	for _, option := range options {
		response.Options = append(response.Options, api.SubscriptionCatalogOption{
			PlanId: option.PlanID, PlanName: option.PlanName, PriceId: option.PriceID,
			IntervalMonths: option.IntervalMonths, Currency: api.SubscriptionCatalogOptionCurrency(option.Currency), AmountCents: option.AmountCents,
		})
	}
	httpContext.JSON(http.StatusOK, response)
}

func writeError(httpContext *gin.Context, status int, code, message string) {
	httpContext.JSON(status, api.ErrorResponse{Code: code, Message: message, RequestId: httpserver.RequestID(httpContext)})
}
