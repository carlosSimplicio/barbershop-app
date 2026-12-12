package expenses

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/establishment"
	"barbershop-app/backend/internal/finance"
	"barbershop-app/backend/internal/platform/pagination"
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

func (handler *Handler) GetExpenses(httpContext *gin.Context, parameters api.GetExpensesParams) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	input, err := readListInput(httpContext, parameters)
	if err != nil {
		writeExpenseError(httpContext, err)
		return
	}
	page, err := handler.expenses.list(httpContext.Request.Context(), principal, input)
	if err != nil {
		writeExpenseError(httpContext, err)
		return
	}
	response := api.ExpensesResponse{
		Status: api.ExpenseStatus(input.Status), Expenses: make([]api.Expense, 0, len(page.Expenses)),
		Today: openapiTypes.Date{Time: page.Today}, TimeZone: page.TimeZone, CanWrite: page.CanWrite,
		Limit: input.Limit, Offset: input.Offset, HasMore: page.HasMore,
	}
	for _, item := range page.Expenses {
		response.Expenses = append(response.Expenses, expenseResponse(item))
	}
	if page.Period != nil {
		response.StartDate, response.EndDate = &openapiTypes.Date{Time: page.Period.Start}, &openapiTypes.Date{Time: page.Period.End}
	}
	httpContext.JSON(http.StatusOK, response)
}

func readListInput(httpContext *gin.Context, parameters api.GetExpensesParams) (listInput, error) {
	values, err := url.ParseQuery(httpContext.Request.URL.RawQuery)
	if err != nil {
		return listInput{}, errMalformedQuery
	}
	input := listInput{Status: string(parameters.Status)}
	input.Limit, input.Offset = readPage(parameters.Limit, parameters.Offset)
	if input.StartDate, err = finance.ReadPeriodDate(values, "start_date"); err != nil {
		return listInput{}, err
	}
	if input.EndDate, err = finance.ReadPeriodDate(values, "end_date"); err != nil {
		return listInput{}, err
	}
	return input, nil
}

func readPage(informedLimit, informedOffset *int) (limit, offset int) {
	limit, offset = pagination.DefaultLimit, pagination.DefaultOffset
	if informedLimit != nil {
		limit = *informedLimit
	}
	if informedOffset != nil {
		offset = *informedOffset
	}
	return limit, offset
}

func (handler *Handler) GetExpenseHistory(httpContext *gin.Context, id uuid.UUID, parameters api.GetExpenseHistoryParams) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	query := historyQuery{ExpenseID: id}
	query.Limit, query.Offset = readPage(parameters.Limit, parameters.Offset)
	page, err := handler.expenses.history(httpContext.Request.Context(), principal, query)
	if err != nil {
		writeExpenseError(httpContext, err)
		return
	}
	response := api.ExpenseHistoryResponse{
		ExpenseId: id, TimeZone: page.TimeZone, Limit: query.Limit, Offset: query.Offset, HasMore: page.HasMore,
		Items: make([]api.ExpenseHistoryItem, 0, len(page.Items)),
	}
	for _, item := range page.Items {
		response.Items = append(response.Items, historyItemResponse(item))
	}
	httpContext.JSON(http.StatusOK, response)
}

func historyItemResponse(item historyItem) api.ExpenseHistoryItem {
	role := api.OperationalAgendaHistoryActorRole(item.ActorRole)
	response := api.ExpenseHistoryItem{
		Id: item.ID, Kind: api.ExpenseHistoryItemKind(item.Kind), ChangedAt: item.ChangedAt, After: historyValuesResponse(item.After),
		Actor: api.OperationalAgendaHistoryActor{Source: "staff", Role: &role},
	}
	if item.Reason != "" {
		response.Reason = &item.Reason
	}
	if item.Before != nil {
		before := historyValuesResponse(*item.Before)
		response.Before = &before
	}
	return response
}

func historyValuesResponse(values expense) api.ExpenseHistoryValues {
	return api.ExpenseHistoryValues{
		Description: values.Description, Category: categoryResponse(values.Category), AmountCents: values.AmountCents,
		PlannedDate: openapiTypes.Date{Time: values.PlannedDate}, PaidDate: optionalDateResponse(values.PaidDate), Status: api.ExpenseStatus(values.Status),
	}
}

func optionalDateResponse(date *time.Time) *openapiTypes.Date {
	if date == nil {
		return nil
	}
	return &openapiTypes.Date{Time: *date}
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
	input.Values.AmountCents = readAmount(fields["amount_cents"])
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

func (handler *Handler) PatchExpense(httpContext *gin.Context, id uuid.UUID) {
	allowed := []string{"description", "category_id", "amount_cents", "planned_date", "paid_date"}
	handler.changeExpense(httpContext, id, allowed, func(principal auth.Principal, reference expenseReference, fields map[string]json.RawMessage) (expenseConfirmation, error) {
		edit, err := readEdit(fields)
		if err != nil {
			return expenseConfirmation{}, err
		}
		return handler.expenses.edit(httpContext.Request.Context(), principal, reference, edit)
	})
}

// readEdit keeps omitted fields nil. Null is refused like any other invalid value.
func readEdit(fields map[string]json.RawMessage) (expenseEdit, error) {
	// The version is always present at this point.
	if len(fields) == 1 {
		return expenseEdit{}, errInvalidRequest
	}
	var edit expenseEdit
	if raw, informed := fields["description"]; informed {
		description := readText(raw)
		edit.Description = &description
	}
	if raw, informed := fields["category_id"]; informed {
		category, err := parseCategoryReference(readText(raw))
		if err != nil {
			return expenseEdit{}, err
		}
		edit.Category = &category
	}
	if raw, informed := fields["amount_cents"]; informed {
		amount := readAmount(raw)
		edit.AmountCents = &amount
	}
	if raw, informed := fields["planned_date"]; informed {
		date, valid := readDate(raw)
		if !valid {
			return expenseEdit{}, errInvalidPlannedDate
		}
		edit.PlannedDate = &date
	}
	if raw, informed := fields["paid_date"]; informed {
		date, valid := readDate(raw)
		if !valid {
			return expenseEdit{}, errInvalidPaidDate
		}
		edit.PaidDate = &date
	}
	return edit, nil
}

func (handler *Handler) PostExpenseCancellation(httpContext *gin.Context, id uuid.UUID) {
	handler.changeExpense(httpContext, id, []string{"reason"}, func(principal auth.Principal, reference expenseReference, fields map[string]json.RawMessage) (expenseConfirmation, error) {
		return handler.expenses.cancel(httpContext.Request.Context(), principal, reference, readText(fields["reason"]))
	})
}

func (handler *Handler) PostExpensePayment(httpContext *gin.Context, id uuid.UUID) {
	handler.changeExpense(httpContext, id, []string{"paid_date"}, func(principal auth.Principal, reference expenseReference, fields map[string]json.RawMessage) (expenseConfirmation, error) {
		raw, informed := fields["paid_date"]
		if !informed {
			return expenseConfirmation{}, errPaidDateRequired
		}
		paidDate, valid := readDate(raw)
		if !valid {
			return expenseConfirmation{}, errInvalidPaidDate
		}
		return handler.expenses.pay(httpContext.Request.Context(), principal, reference, paidDate)
	})
}

func (handler *Handler) PostExpensePaymentReversal(httpContext *gin.Context, id uuid.UUID) {
	handler.changeExpense(httpContext, id, []string{"reason"}, func(principal auth.Principal, reference expenseReference, fields map[string]json.RawMessage) (expenseConfirmation, error) {
		return handler.expenses.revertPayment(httpContext.Request.Context(), principal, reference, readText(fields["reason"]))
	})
}

// changeExpense reads the version every change requires and leaves the other allowed fields to apply.
func (handler *Handler) changeExpense(httpContext *gin.Context, id uuid.UUID, allowed []string, apply func(auth.Principal, expenseReference, map[string]json.RawMessage) (expenseConfirmation, error)) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	fields, err := readFields(httpContext, append([]string{"version"}, allowed...)...)
	if err != nil {
		writeExpenseError(httpContext, err)
		return
	}
	version, valid := readVersion(fields["version"])
	if !valid {
		writeExpenseError(httpContext, errInvalidVersion)
		return
	}
	result, err := apply(principal, expenseReference{ID: id, Version: version}, fields)
	if err != nil {
		writeExpenseError(httpContext, err)
		return
	}
	writeExpense(httpContext, http.StatusOK, result)
}

// readVersion accepts only the exact text a response carries.
func readVersion(raw json.RawMessage) (int64, bool) {
	text := readText(raw)
	version, err := strconv.ParseInt(text, 10, 64)
	return version, err == nil && version >= 0 && strconv.FormatInt(version, 10) == text
}

// readAmount returns zero, which the domain refuses, for anything that is not an integer.
func readAmount(raw json.RawMessage) int64 {
	var amount int64
	if json.Unmarshal(raw, &amount) != nil {
		return 0
	}
	return amount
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
		PaidDate: optionalDateResponse(item.PaidDate), Overdue: item.Overdue, CanceledAt: item.CanceledAt,
	}
	if item.CancellationReason != "" {
		response.CancellationReason = &item.CancellationReason
	}
	return response
}
