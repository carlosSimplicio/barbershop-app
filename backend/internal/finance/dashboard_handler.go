package finance

import (
	"errors"
	"log/slog"
	"net/http"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/platform/httpserver"
	api "barbershop-app/backend/openapi/generated"

	"github.com/gin-gonic/gin"
	openapiTypes "github.com/oapi-codegen/runtime/types"
)

func (handler *Handler) GetFinancialDashboard(httpContext *gin.Context) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	query, result, err := handler.dashboard.read(httpContext.Request.Context(), principal, httpContext.Request.URL.RawQuery)
	if err != nil {
		writeDashboardError(httpContext, err)
		return
	}
	httpContext.JSON(http.StatusOK, dashboardResponse(query, result))
}

func dashboardResponse(query dashboardQuery, result dashboardResult) api.FinancialDashboardResponse {
	response := api.FinancialDashboardResponse{
		StartDate: openapiTypes.Date{Time: result.Period.Start}, EndDate: openapiTypes.Date{Time: result.Period.End},
		TimeZone: result.TimeZone, Summary: summaryResponse(result.Summary),
		ServiceRecords: api.FinancialDashboardServicePage{
			Items: make([]api.FinancialDashboardServiceRecord, 0, len(result.Services)), HasMore: result.HasMoreServices,
			Limit: query.ServicePage.Limit, Offset: query.ServicePage.Offset,
		},
	}
	for _, record := range result.Services {
		item := api.FinancialDashboardServiceRecord{
			Id: record.ID, ProfessionalId: record.ProfessionalID, ProfessionalName: record.ProfessionalName,
			ServiceId: record.ServiceID, ServiceName: record.ServiceName, RecognizedAt: record.RecognizedAt,
			ChargedAmountCents: record.ChargedAmountCents, CommissionAmountCents: record.CommissionAmountCents,
		}
		if record.PaymentMethod != "" {
			method := api.OperationalAgendaPaymentMethod(record.PaymentMethod)
			item.PaymentMethod = &method
		}
		response.ServiceRecords.Items = append(response.ServiceRecords.Items, item)
	}
	if expenses := result.Expenses; expenses != nil {
		response.Expenses = &api.FinancialDashboardExpenses{
			Items: make([]api.FinancialDashboardExpense, 0, len(expenses.Items)), HasMore: expenses.HasMore,
			Limit: query.ExpensePage.Limit, Offset: query.ExpensePage.Offset,
			TotalCents: expenses.TotalCents, NetIncomeCents: expenses.NetIncomeCents,
		}
		for _, expense := range expenses.Items {
			response.Expenses.Items = append(response.Expenses.Items, api.FinancialDashboardExpense{
				Id: expense.ID, Description: expense.Description, CategoryName: expense.CategoryName,
				PaidDate: openapiTypes.Date{Time: expense.PaidDate}, AmountCents: expense.AmountCents,
			})
		}
	}
	return response
}

func writeDashboardError(httpContext *gin.Context, err error) {
	var period *PeriodError
	var field *dashboardFieldError
	switch {
	case errors.Is(err, errForbidden):
		writeError(httpContext, http.StatusForbidden, "forbidden", "Você não pode consultar o painel financeiro.")
	case errors.As(err, &period):
		writeFieldError(httpContext, period.Field, period.Code, period.Message)
	case errors.As(err, &field):
		writeFieldError(httpContext, field.Field, field.Code, field.Message)
	default:
		slog.Error("financial_dashboard_query_failed", "request_id", httpserver.RequestID(httpContext))
		writeError(httpContext, http.StatusInternalServerError, "internal_error", "Não foi possível consultar o painel financeiro.")
	}
}
