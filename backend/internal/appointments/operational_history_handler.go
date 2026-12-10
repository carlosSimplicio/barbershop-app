package appointments

import (
	"net/http"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/platform/pagination"
	api "barbershop-app/backend/openapi/generated"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (handler *AgendaHandler) GetHistory(httpContext *gin.Context, id uuid.UUID, parameters api.GetOperationalAppointmentHistoryParams) {
	httpContext.Header("Cache-Control", "no-store")
	principal, ok := auth.RequirePrincipal(httpContext)
	if !ok {
		return
	}
	limit, offset := pagination.DefaultLimit, pagination.DefaultOffset
	if parameters.Limit != nil {
		limit = *parameters.Limit
	}
	if parameters.Offset != nil {
		offset = *parameters.Offset
	}
	page, err := handler.service.history(httpContext.Request.Context(), principal, id, limit, offset)
	if err != nil {
		writeAgendaError(httpContext, err)
		return
	}
	items := make([]api.OperationalAgendaHistoryItem, 0, len(page.Items))
	for _, item := range page.Items {
		response, err := agendaHistoryResponse(item)
		if err != nil {
			writeAgendaError(httpContext, err)
			return
		}
		items = append(items, response)
	}
	httpContext.JSON(http.StatusOK, api.OperationalAgendaHistoryResponse{
		AppointmentId: id, TimeZone: page.TimeZone, Items: items, Limit: limit, Offset: offset, HasMore: page.HasMore,
	})
}

func agendaHistoryResponse(item agendaHistoryItem) (api.OperationalAgendaHistoryItem, error) {
	var result api.OperationalAgendaHistoryItem
	actor := api.OperationalAgendaHistoryActor{Source: api.OperationalAgendaHistoryActorSource(item.Source)}
	if item.ActorRole != "" {
		role := api.OperationalAgendaHistoryActorRole(item.ActorRole)
		actor.Role = &role
	}
	if item.ActorName != "" {
		actor.ProfessionalName = &item.ActorName
	}
	if item.Kind == "state_change" {
		change := api.OperationalAgendaStateHistory{
			Id: item.ID, Kind: "state_change", ChangedAt: item.ChangedAt, Actor: actor,
			PreviousState: api.OperationalAgendaHistoryState(item.PreviousState),
			NewState:      api.OperationalAgendaHistoryState(item.NewState),
		}
		if item.Reason != "" {
			change.Reason = &item.Reason
		}
		err := result.FromOperationalAgendaStateHistory(change)
		return result, err
	}
	err := result.FromOperationalAgendaReschedulingHistory(api.OperationalAgendaReschedulingHistory{
		Id: item.ID, Kind: "rescheduling", ChangedAt: item.ChangedAt, Actor: actor,
		Before: agendaHistorySnapshot(item.Before), After: agendaHistorySnapshot(item.After),
	})
	return result, err
}

func agendaHistorySnapshot(slot agendaHistorySlot) api.OperationalAgendaReschedulingSnapshot {
	return api.OperationalAgendaReschedulingSnapshot{
		StartsAt: slot.StartsAt, EndsAt: slot.EndsAt, PriceCents: slot.PriceCents, DurationMinutes: slot.DurationMinutes,
		ProfessionalName: slot.ProfessionalName, ServiceName: slot.ServiceName,
	}
}
