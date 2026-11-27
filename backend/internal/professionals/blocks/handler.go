package blocks

import (
	"errors"
	"log/slog"
	"net/http"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/platform/httpserver"
	"barbershop-app/backend/internal/platform/pagination"
	api "barbershop-app/backend/openapi/generated"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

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
	input := ListInput{View: UpcomingView, Limit: pagination.DefaultLimit, Offset: pagination.DefaultOffset}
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
		Items: items, Limit: input.Limit, Offset: input.Offset, HasMore: page.HasMore,
	})
}

func blockResponse(block Block) api.ProfessionalScheduleBlock {
	return api.ProfessionalScheduleBlock{
		Id: block.ID, StartsAt: block.StartsAt, EndsAt: block.EndsAt,
		Status: api.ProfessionalScheduleBlockStatus(block.Status), Reason: block.Reason,
	}
}

func writeError(httpContext *gin.Context, err error) {
	var validation *fieldError
	if errors.As(err, &validation) {
		fields := []api.FieldError{{Field: validation.Field, Code: validation.Code, Message: validation.Message}}
		httpContext.JSON(http.StatusBadRequest, api.ErrorResponse{
			Code: "validation_failed", Message: "Verifique os campos informados.", RequestId: httpserver.RequestID(httpContext), Fields: &fields,
		})
		return
	}
	status, code, message := http.StatusInternalServerError, "internal_error", "Não foi possível concluir a operação."
	switch {
	case errors.Is(err, ErrNotFound):
		status, code, message = http.StatusNotFound, "not_found", "Recurso não encontrado."
	default:
		slog.Error("professional_schedule_blocks_operation_failed", "request_id", httpserver.RequestID(httpContext))
	}
	httpContext.JSON(status, api.ErrorResponse{Code: code, Message: message, RequestId: httpserver.RequestID(httpContext)})
}
