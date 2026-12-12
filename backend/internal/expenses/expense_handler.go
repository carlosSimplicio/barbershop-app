package expenses

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/establishment"
	api "barbershop-app/backend/openapi/generated"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapiTypes "github.com/oapi-codegen/runtime/types"
)

func (handler *Handler) PostExpense(httpContext *gin.Context) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	input, err := readCreateInput(httpContext)
	if err != nil {
		writeExpenseError(httpContext, err)
		return
	}
	result, err := handler.expenses.create(httpContext.Request.Context(), principal, input)
	if err != nil {
		writeExpenseError(httpContext, err)
		return
	}
	writeExpense(httpContext, http.StatusCreated, result)
}

func readCreateInput(httpContext *gin.Context) (createInput, error) {
	fields, err := readFields(httpContext, "operation_key", "description", "category_id", "amount_cents", "planned_date", "paid_date", "status", "time_zone")
	if err != nil {
		return createInput{}, err
	}
	input := createInput{TimeZone: readText(fields["time_zone"])}
	input.OperationKey, err = uuid.Parse(readText(fields["operation_key"]))
	if err != nil || input.OperationKey.Version() != 4 || input.OperationKey.Variant() != uuid.RFC4122 {
		return createInput{}, errInvalidOperationKey
	}
	if !establishment.IsTimeZoneValid(input.TimeZone) {
		return createInput{}, errInvalidTimeZone
	}
	input.Values.Description, input.Values.Status = readText(fields["description"]), readText(fields["status"])
	if input.Values.Category, err = parseCategoryReference(readText(fields["category_id"])); err != nil {
		return createInput{}, err
	}
	// Null and a missing amount stay zero, which the domain refuses.
	if raw, informed := fields["amount_cents"]; informed && json.Unmarshal(raw, &input.Values.AmountCents) != nil {
		return createInput{}, errInvalidAmount
	}
	plannedDate, valid := readDate(fields["planned_date"])
	if !valid {
		return createInput{}, errInvalidPlannedDate
	}
	input.Values.PlannedDate = plannedDate
	if raw, informed := fields["paid_date"]; informed {
		paidDate, valid := readDate(raw)
		if !valid {
			return createInput{}, errInvalidPaidDate
		}
		input.Values.PaidDate = &paidDate
	}
	return input, nil
}

func readDate(raw json.RawMessage) (time.Time, bool) {
	date, err := time.Parse(time.DateOnly, readText(raw))
	return date, err == nil
}

func writeExpense(httpContext *gin.Context, status int, result expenseConfirmation) {
	httpContext.JSON(status, api.ExpenseConfirmation{Expense: expenseResponse(result.Expense), TimeZone: result.TimeZone})
}

func expenseResponse(item expense) api.Expense {
	response := api.Expense{
		Id: item.ID, Version: strconv.FormatInt(item.Version, 10), Description: item.Description, Category: categoryResponse(item.Category),
		AmountCents: item.AmountCents, PlannedDate: openapiTypes.Date{Time: item.PlannedDate}, Status: api.ExpenseStatus(item.Status),
		Overdue: item.Overdue, CanceledAt: item.CanceledAt,
	}
	if item.PaidDate != nil {
		response.PaidDate = &openapiTypes.Date{Time: *item.PaidDate}
	}
	if item.CancellationReason != "" {
		response.CancellationReason = &item.CancellationReason
	}
	return response
}
