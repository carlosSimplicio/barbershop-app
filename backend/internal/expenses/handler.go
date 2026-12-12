package expenses

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"unicode/utf8"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/finance"
	"barbershop-app/backend/internal/platform/httpserver"
	api "barbershop-app/backend/openapi/generated"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const maxBodyBytes = 8 * 1024

type Handler struct {
	categories *CategoryService
	expenses   *Service
}

func NewHandler(categories *CategoryService, expenses *Service) *Handler {
	return &Handler{categories: categories, expenses: expenses}
}

func (handler *Handler) GetExpenseCategories(httpContext *gin.Context) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	list, err := handler.categories.list(httpContext.Request.Context(), principal)
	if err != nil {
		writeExpenseError(httpContext, err)
		return
	}
	categories := make([]api.ExpenseCategory, 0, len(list.Categories))
	for _, item := range list.Categories {
		categories = append(categories, categoryResponse(item))
	}
	httpContext.JSON(http.StatusOK, api.ExpenseCategoriesResponse{Categories: categories, CanWrite: list.CanWrite})
}

func (handler *Handler) PostExpenseCategory(httpContext *gin.Context) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	fields, err := readFields(httpContext, "name")
	if err != nil {
		writeExpenseError(httpContext, err)
		return
	}
	created, err := handler.categories.create(httpContext.Request.Context(), principal, readText(fields["name"]))
	if err != nil {
		writeExpenseError(httpContext, err)
		return
	}
	httpContext.JSON(http.StatusCreated, categoryResponse(created))
}

func (handler *Handler) PatchExpenseCategory(httpContext *gin.Context, id uuid.UUID) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	fields, err := readFields(httpContext, "name", "active")
	if err != nil {
		writeExpenseError(httpContext, err)
		return
	}
	var change categoryChange
	if raw, informed := fields["name"]; informed {
		name := readText(raw)
		change.Name = &name
	}
	if raw, informed := fields["active"]; informed {
		if json.Unmarshal(raw, &change.Active) != nil || change.Active == nil {
			writeExpenseError(httpContext, errInvalidCategoryStatus)
			return
		}
	}
	updated, err := handler.categories.update(httpContext.Request.Context(), principal, id, change)
	if err != nil {
		writeExpenseError(httpContext, err)
		return
	}
	httpContext.JSON(http.StatusOK, categoryResponse(updated))
}

// readFields keeps each value raw, so a missing field, null and an empty value remain distinct.
func readFields(httpContext *gin.Context, allowed ...string) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := httpserver.DecodeJSONRequest(httpContext, &fields, maxBodyBytes); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, err
		}
		return nil, errInvalidRequest
	}
	known := 0
	for _, field := range allowed {
		if _, informed := fields[field]; informed {
			known++
		}
	}
	if fields == nil || known != len(fields) {
		return nil, errInvalidRequest
	}
	return fields, nil
}

// readText returns an empty string for anything that is not valid text, which every caller refuses.
func readText(raw json.RawMessage) string {
	var text string
	// The decoder replaces malformed UTF-8 rather than returning an error.
	if !utf8.Valid(raw) || bytes.Equal(raw, []byte("null")) || json.Unmarshal(raw, &text) != nil {
		return ""
	}
	return text
}

func categoryResponse(item category) api.ExpenseCategory {
	if item.DefaultCode != "" {
		return api.ExpenseCategory{Id: item.DefaultCode, Kind: "default", Name: item.Name, Active: item.Active}
	}
	return api.ExpenseCategory{Id: item.ID.String(), Kind: "custom", Name: item.Name, Active: item.Active}
}

func writeExpenseError(httpContext *gin.Context, err error) {
	var tooLarge *http.MaxBytesError
	var refusal *fieldError
	var periodRefusal *finance.PeriodError
	switch {
	case errors.As(err, &tooLarge):
		writeError(httpContext, http.StatusRequestEntityTooLarge, "request_too_large", "Os dados enviados excedem o tamanho aceito.")
	case errors.Is(err, errInvalidRequest):
		writeError(httpContext, http.StatusBadRequest, "invalid_request", "Verifique os dados informados.")
	case errors.As(err, &refusal):
		writeFieldError(httpContext, http.StatusBadRequest, refusal.Field, refusal.Code, refusal.Message)
	case errors.As(err, &periodRefusal):
		writeFieldError(httpContext, http.StatusBadRequest, periodRefusal.Field, periodRefusal.Code, periodRefusal.Message)
	case errors.Is(err, errCategoryNameUnavailable):
		writeFieldError(httpContext, http.StatusConflict, "name", "category_name_unavailable", "Já existe uma categoria com este nome.")
	case errors.Is(err, errForbidden):
		writeError(httpContext, http.StatusForbidden, "forbidden", "Você não pode administrar despesas.")
	case errors.Is(err, entitlements.ErrReadOnly):
		writeError(httpContext, http.StatusForbidden, "read_only", "O estabelecimento está em modo somente leitura.")
	case errors.Is(err, errMalformedQuery):
		httpserver.WriteQueryValidationError(httpContext, http.StatusBadRequest)
	case errors.Is(err, errStalePrincipal):
		writeError(httpContext, http.StatusUnauthorized, "authentication_required", "Entre novamente para continuar.")
	case errors.Is(err, errTimeZoneChanged):
		writeError(httpContext, http.StatusConflict, "time_zone_changed", "O fuso do estabelecimento mudou. Confira as datas da despesa.")
	case errors.Is(err, errOperationConflict):
		writeError(httpContext, http.StatusConflict, "operation_conflict", "Esta tentativa já foi confirmada com outros dados.")
	case errors.Is(err, errExpenseChanged):
		writeError(httpContext, http.StatusConflict, "expense_changed", "A despesa mudou. Consulte os dados atuais antes de continuar.")
	case errors.Is(err, errExpenseNotFound):
		writeError(httpContext, http.StatusNotFound, "not_found", "Despesa não encontrada.")
	case errors.Is(err, errCategoryNotFound):
		writeError(httpContext, http.StatusNotFound, "not_found", "Categoria não encontrada.")
	default:
		slog.Error("expense_operation_failed", "request_id", httpserver.RequestID(httpContext))
		writeError(httpContext, http.StatusInternalServerError, "internal_error", "Não foi possível concluir a operação.")
	}
}

func writeError(httpContext *gin.Context, status int, code, message string) {
	httpContext.JSON(status, api.ErrorResponse{Code: code, Message: message, RequestId: httpserver.RequestID(httpContext)})
}

// writeFieldError reports validation failures with the shared code and conflicts with the specific one.
func writeFieldError(httpContext *gin.Context, status int, field, code, message string) {
	response := api.ErrorResponse{
		Code: "validation_failed", Message: "Verifique os campos informados.", RequestId: httpserver.RequestID(httpContext),
		Fields: &[]api.FieldError{{Field: field, Code: code, Message: message}},
	}
	if status == http.StatusConflict {
		response.Code, response.Message = code, message
	}
	httpContext.JSON(status, response)
}
