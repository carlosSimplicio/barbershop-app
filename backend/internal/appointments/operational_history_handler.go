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
	actor := agendaHistoryActorResponse(item)
	var err error
	switch item.Kind {
	case "state_change":
		change := api.OperationalAgendaStateHistory{
			Id: item.ID, Kind: "state_change", ChangedAt: item.ChangedAt, Actor: actor,
			PreviousState: api.OperationalAgendaHistoryState(item.PreviousState),
			NewState:      api.OperationalAgendaHistoryState(item.NewState),
		}
		if item.Reason != "" {
			change.Reason = &item.Reason
		}
		err = result.FromOperationalAgendaStateHistory(change)
	case "receipt_correction":
		err = result.FromOperationalAgendaReceiptCorrectionHistory(receiptCorrectionResponse(item, actor))
	case "receipt_void":
		err = result.FromOperationalAgendaReceiptVoidHistory(receiptVoidResponse(item, actor))
	default:
		err = result.FromOperationalAgendaReschedulingHistory(api.OperationalAgendaReschedulingHistory{
			Id: item.ID, Kind: "rescheduling", ChangedAt: item.ChangedAt, Actor: actor,
			Before: agendaHistorySnapshot(item.Before), After: agendaHistorySnapshot(item.After),
		})
	}
	return result, err
}

func agendaHistoryActorResponse(item agendaHistoryItem) api.OperationalAgendaHistoryActor {
	actor := api.OperationalAgendaHistoryActor{Source: api.OperationalAgendaHistoryActorSource(item.Source)}
	if item.ActorRole != "" {
		role := api.OperationalAgendaHistoryActorRole(item.ActorRole)
		actor.Role = &role
	}
	if item.ActorName != "" {
		actor.ProfessionalName = &item.ActorName
	}
	return actor
}

func receiptCorrectionResponse(item agendaHistoryItem, actor api.OperationalAgendaHistoryActor) api.OperationalAgendaReceiptCorrectionHistory {
	return api.OperationalAgendaReceiptCorrectionHistory{
		Id: item.ID, Kind: "receipt_correction", ChangedAt: item.ChangedAt, Actor: actor, Reason: item.Reason,
		Before: agendaReceiptResponse(item.Receipt), After: agendaReceiptResponse(item.NewReceipt),
	}
}

func receiptVoidResponse(item agendaHistoryItem, actor api.OperationalAgendaHistoryActor) api.OperationalAgendaReceiptVoidHistory {
	return api.OperationalAgendaReceiptVoidHistory{
		Id: item.ID, Kind: "receipt_void", ChangedAt: item.ChangedAt, Actor: actor, Reason: item.Reason,
		Receipt: agendaReceiptResponse(item.Receipt),
	}
}

func agendaReceiptResponse(receipt agendaHistoryReceipt) api.OperationalAgendaReceipt {
	response := api.OperationalAgendaReceipt{
		ChargedAmountCents: receipt.ChargedAmountCents, CommissionAmountCents: receipt.CommissionAmountCents,
	}
	if receipt.PaymentMethod != "" {
		method := api.OperationalAgendaPaymentMethod(receipt.PaymentMethod)
		response.PaymentMethod = &method
	}
	return response
}

func agendaHistorySnapshot(slot agendaHistorySlot) api.OperationalAgendaReschedulingSnapshot {
	return api.OperationalAgendaReschedulingSnapshot{
		StartsAt: slot.StartsAt, EndsAt: slot.EndsAt, PriceCents: slot.PriceCents, DurationMinutes: slot.DurationMinutes,
		ProfessionalName: slot.ProfessionalName, ServiceName: slot.ServiceName,
	}
}
