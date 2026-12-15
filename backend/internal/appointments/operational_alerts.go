package appointments

import (
	"context"
	"errors"
	"net/http"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/platform/pagination"
	api "barbershop-app/backend/openapi/generated"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type agendaAlert struct {
	Appointment          agendaAppointment
	ServiceInactive      bool
	ProfessionalInactive bool
	AccessExpired        bool
}

type agendaAlertsPage struct {
	TimeZone string
	AsOf     time.Time
	Items    []agendaAlert
	HasMore  bool
}

func (service *AgendaService) alerts(ctx context.Context, principal auth.Principal, limit, offset int) (agendaAlertsPage, error) {
	if principal.Role != "owner" {
		return agendaAlertsPage{}, errAgendaForbidden
	}
	tenant, _, err := resolveAgendaScope(principal, uuid.NullUUID{})
	if err != nil {
		return agendaAlertsPage{}, err
	}
	if err := validateAgendaPagination(limit, offset); err != nil {
		return agendaAlertsPage{}, err
	}
	return service.store.readAgendaAlerts(ctx, tenant, limit, offset, service.now, service.access.RequireWriteAt)
}

func (store *PostgresStore) readAgendaAlerts(ctx context.Context, tenant uuid.UUID, limit, offset int, now func() time.Time,
	requireWrite agendaWriteAtCheck) (agendaAlertsPage, error) {
	var page agendaAlertsPage
	err := pgx.BeginTxFunc(ctx, store.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		queries := db.New(tx)
		establishmentID := dbUUID(tenant)
		zone, err := queries.GetOperationalAgendaTimeZone(ctx, establishmentID)
		if err != nil {
			return err
		}
		asOf := now().UTC()
		accessErr := requireWrite(ctx, tenant.String(), entitlements.NewPostgresStore(tx), asOf)
		if accessErr != nil && !errors.Is(accessErr, entitlements.ErrReadOnly) {
			return accessErr
		}
		rows, err := queries.ListOperationalAgendaAlerts(ctx, db.ListOperationalAgendaAlertsParams{
			EstablishmentID: establishmentID, AsOf: dbTime(asOf), IncludeExpired: accessErr == nil,
			PageSize: int32(limit + 1), PageOffset: int32(offset),
		})
		if err != nil {
			return err
		}
		page = agendaAlertsPage{
			TimeZone: zone, AsOf: asOf, Items: make([]agendaAlert, 0, min(len(rows), limit)), HasMore: len(rows) > limit,
		}
		for _, row := range rows[:min(len(rows), limit)] {
			page.Items = append(page.Items, agendaAlert{
				Appointment: agendaAppointment{
					ID: row.ID.Bytes, ProfessionalID: row.ProfessionalID.Bytes, ServiceID: row.ServiceID.Bytes,
					ProfessionalName: row.ProfessionalName, ServiceName: row.ServiceName, ClientName: row.ClientName,
					StartsAt: row.StartsAt.Time.UTC(), EndsAt: row.EndsAt.Time.UTC(), State: row.State, Version: row.ScheduleVersion,
					PriceCents: row.PriceCents,
				},
				ServiceInactive: row.ServiceInactive.Bool, ProfessionalInactive: row.ProfessionalInactive.Bool, AccessExpired: row.AccessExpired,
			})
		}
		return nil
	})
	return page, err
}

func (handler *AgendaHandler) GetAlerts(httpContext *gin.Context, parameters api.GetOperationalAgendaAlertsParams) {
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
	page, err := handler.service.alerts(httpContext.Request.Context(), principal, limit, offset)
	if err != nil {
		writeAgendaError(httpContext, err)
		return
	}
	items := make([]api.OperationalAgendaAlert, 0, len(page.Items))
	for _, item := range page.Items {
		items = append(items, api.OperationalAgendaAlert{
			Appointment:     agendaAppointmentResponse(item.Appointment),
			ServiceInactive: item.ServiceInactive, ProfessionalInactive: item.ProfessionalInactive,
			AccessExpired: item.AccessExpired,
		})
	}
	httpContext.JSON(http.StatusOK, api.OperationalAgendaAlertsResponse{
		TimeZone: page.TimeZone, AsOf: page.AsOf, Limit: limit, Offset: offset, HasMore: page.HasMore, Items: items,
	})
}
