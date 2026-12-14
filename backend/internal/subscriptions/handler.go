package subscriptions

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/platform/httpserver"
	api "barbershop-app/backend/openapi/generated"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const maxBodyBytes = 4 * 1024

type Handler struct {
	catalog  *CatalogService
	checkout *CheckoutService
	status   *StatusService
}

func NewHandler(catalog *CatalogService, checkout *CheckoutService, status *StatusService) *Handler {
	return &Handler{catalog: catalog, checkout: checkout, status: status}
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

func (handler *Handler) PostSubscription(httpContext *gin.Context) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	fields, err := readSubscriptionFields(httpContext, 2)
	var input checkoutInput
	if err != nil || json.Unmarshal(fields["operation_key"], &input.operationKey) != nil || input.operationKey == uuid.Nil ||
		json.Unmarshal(fields["price_id"], &input.priceID) != nil || input.priceID == uuid.Nil {
		writeError(httpContext, http.StatusBadRequest, "validation_failed", "Informe uma opção de assinatura e uma chave de contratação válidas.")
		return
	}
	confirmed, err := handler.checkout.checkout(httpContext.Request.Context(), principal, input)
	if err != nil {
		writeSubscriptionError(httpContext, err)
		return
	}
	httpContext.JSON(http.StatusCreated, api.SubscriptionPurchase{
		SubscriptionId: confirmed.subscriptionID, PeriodId: confirmed.periodID, PriceId: confirmed.priceID,
		IntervalMonths: confirmed.intervalMonths, AmountCents: confirmed.amountCents, Currency: api.SubscriptionPurchaseCurrency(confirmed.currency),
		StartsAt: confirmed.startsAt, EndsAt: confirmed.endsAt,
	})
}

func readSubscriptionFields(httpContext *gin.Context, fieldCount int) (map[string]json.RawMessage, error) {
	var payload json.RawMessage
	if err := httpserver.DecodeJSONRequest(httpContext, &payload, maxBodyBytes); err != nil {
		return nil, err
	}
	return httpserver.DecodeJSONObject(payload, fieldCount)
}

func (handler *Handler) GetSubscription(httpContext *gin.Context) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	overview, err := handler.status.read(httpContext.Request.Context(), principal)
	if err != nil {
		writeSubscriptionError(httpContext, err)
		return
	}
	httpContext.JSON(http.StatusOK, overviewResponse(overview))
}

func (handler *Handler) PutSubscriptionAutoRenewal(httpContext *gin.Context, subscriptionID uuid.UUID) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	fields, err := readSubscriptionFields(httpContext, 2)
	var enabled *bool
	var periodID uuid.UUID
	if err != nil || json.Unmarshal(fields["auto_renew"], &enabled) != nil || enabled == nil ||
		json.Unmarshal(fields["expected_period_id"], &periodID) != nil || periodID == uuid.Nil || subscriptionID == uuid.Nil {
		writeError(httpContext, http.StatusBadRequest, "validation_failed", "Informe o período da assinatura e o estado da renovação.")
		return
	}
	overview, err := handler.status.changeAutoRenewal(httpContext.Request.Context(), principal, renewalChange{
		subscriptionID: subscriptionID, periodID: periodID, enabled: *enabled,
	})
	if err != nil {
		writeSubscriptionError(httpContext, err)
		return
	}
	httpContext.JSON(http.StatusOK, overviewResponse(overview))
}

func overviewResponse(overview subscriptionOverview) api.SubscriptionOverview {
	response := api.SubscriptionOverview{
		Status: api.SubscriptionLifecycleStatus(overview.status), TimeZone: overview.snapshot.timeZone,
		BillingMode: api.Disabled, CanSubscribe: overview.canSubscribe, CanCancel: overview.canCancel, CanResume: overview.canResume,
		CanWrite: overview.snapshot.canWrite,
	}
	if overview.billingAvailable {
		response.BillingMode = api.Simulated
	}
	if trial := overview.snapshot.trial; trial != nil {
		status := api.TrialStatusExpired
		if overview.trialActive {
			status = api.TrialStatusActive
		}
		response.Trial = &api.EstablishmentTrial{Status: status, StartsAt: trial.startsAt, EndsAt: trial.endsAt}
	}
	if contract := overview.snapshot.contract; contract != nil {
		response.Subscription = &api.SubscriptionContract{
			Id: contract.id, PriceId: contract.priceID, CurrentPeriodId: contract.periodID,
			AmountCents: contract.amountCents, Currency: api.SubscriptionContractCurrency(contract.currency), IntervalMonths: contract.intervalMonths,
			CurrentPeriodStart: contract.period.startsAt, CurrentPeriodEnd: contract.period.endsAt,
			AutoRenew: contract.autoRenew, NextRenewalAt: contract.nextRenewalAt,
		}
	}
	return response
}

func writeSubscriptionError(httpContext *gin.Context, err error) {
	switch {
	case errors.Is(err, errForbidden):
		writeError(httpContext, http.StatusForbidden, "forbidden", "Você não pode administrar a assinatura.")
	case errors.Is(err, errSubscriptionPriceChanged):
		writeError(httpContext, http.StatusConflict, "subscription_price_changed", "Essa opção mudou. Consulte os planos e confirme o preço vigente.")
	case errors.Is(err, errSubscriptionInProgress):
		writeError(httpContext, http.StatusConflict, "subscription_in_progress", "Já existe uma assinatura em curso.")
	case errors.Is(err, errSubscriptionNotFound):
		writeError(httpContext, http.StatusNotFound, "subscription_not_found", "Assinatura não encontrada.")
	case errors.Is(err, errSubscriptionStateChanged):
		writeError(httpContext, http.StatusConflict, "subscription_state_changed", "A situação da assinatura mudou. Atualize a consulta para continuar.")
	case errors.Is(err, errIdempotencyConflict):
		writeError(httpContext, http.StatusConflict, "idempotency_conflict", "Essa tentativa já foi usada para outra opção.")
	case errors.Is(err, errBillingUnavailable):
		writeError(httpContext, http.StatusServiceUnavailable, "subscription_billing_unavailable", "A cobrança da assinatura está indisponível no momento.")
	default:
		slog.Error("subscription_request_failed", "request_id", httpserver.RequestID(httpContext))
		writeError(httpContext, http.StatusInternalServerError, "internal_error", "Não foi possível concluir a solicitação da assinatura.")
	}
}
