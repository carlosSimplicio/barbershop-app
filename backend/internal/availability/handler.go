package availability

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/platform/httpserver"
	"barbershop-app/backend/internal/platform/ratelimit"
	api "barbershop-app/backend/openapi/generated"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapitypes "github.com/oapi-codegen/runtime/types"
)

const (
	queryTimeout        = 5 * time.Second
	canonicalUUIDLength = 36
)

var ErrLookupBusy = errors.New("public availability queue is full")

type dayFinder interface {
	Find(context.Context, Query, string) (Day, error)
}

type Handler struct {
	finder   dayFinder
	inFlight chan struct{}
	pending  chan struct{}
}

func NewHandler(finder dayFinder, sharedPoolCapacity int32) *Handler {
	// Keep capacity available for other flows while public queries wait on database locks.
	maxConcurrent := max(1, int(sharedPoolCapacity)/2)
	return &Handler{
		finder:   finder,
		inFlight: make(chan struct{}, maxConcurrent),
		// Bound the total to one waiting request per concurrent lookup.
		pending: make(chan struct{}, 2*maxConcurrent),
	}
}

func (handler *Handler) Get(httpContext *gin.Context, slug string) {
	query, valid := parseQuery(slug, httpContext.Request.URL.RawQuery)
	if !valid {
		httpserver.WriteQueryValidationError(httpContext, http.StatusBadRequest)
		return
	}
	requestContext := httpContext.Request.Context()
	var day Day
	err := handler.RunLookup(requestContext, func(ctx context.Context) error {
		var err error
		day, err = handler.finder.Find(ctx, query, httpContext.ClientIP())
		return err
	})
	if errors.Is(requestContext.Err(), context.Canceled) {
		return
	}
	if err != nil {
		writeLookupError(httpContext, err)
		return
	}

	slots := make([]api.PublicAvailabilitySlot, 0, len(day.Slots))
	for _, slot := range day.Slots {
		slots = append(slots, api.PublicAvailabilitySlot{StartsAt: slot.StartsAt.UTC(), EndsAt: slot.EndsAt.UTC()})
	}
	httpContext.JSON(http.StatusOK, api.PublicAvailabilityResponse{Date: openapitypes.Date{Time: query.Date}, TimeZone: day.TimeZone, Slots: slots})
}

func parseQuery(slug, rawQuery string) (Query, bool) {
	values, err := url.ParseQuery(rawQuery)
	serviceIDs, professionalIDs, dates := values["service_id"], values["professional_id"], values["date"]
	if err != nil || len(serviceIDs) != 1 || len(professionalIDs) != 1 || len(dates) != 1 {
		return Query{}, false
	}
	// uuid.Parse also accepts compact UUIDs, brace-delimited UUIDs and URNs.
	if len(serviceIDs[0]) != canonicalUUIDLength || len(professionalIDs[0]) != canonicalUUIDLength {
		return Query{}, false
	}
	serviceID, serviceErr := uuid.Parse(serviceIDs[0])
	professionalID, professionalErr := uuid.Parse(professionalIDs[0])
	date, dateErr := time.Parse(time.DateOnly, dates[0])
	if serviceErr != nil || professionalErr != nil || dateErr != nil || date.Format(time.DateOnly) != dates[0] {
		return Query{}, false
	}
	return Query{Slug: slug, ServiceID: serviceID, ProfessionalID: professionalID, Date: date}, true
}

// RunLookup shares one deadline and capacity budget with other public slot lookups.
func (handler *Handler) RunLookup(requestContext context.Context, lookup func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(requestContext, queryTimeout)
	defer cancel()
	select {
	case handler.pending <- struct{}{}:
		defer func() { <-handler.pending }()
	default:
		return ErrLookupBusy
	}

	select {
	case handler.inFlight <- struct{}{}:
		defer func() { <-handler.inFlight }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	err := lookup(ctx)
	if contextErr := ctx.Err(); contextErr != nil {
		return contextErr
	}
	return err
}

func writeLookupError(httpContext *gin.Context, err error) {
	var rateError ratelimit.Error
	switch {
	case errors.As(err, &rateError):
		httpserver.SetRetryAfter(httpContext, rateError.RetryAfter)
		writeError(httpContext, http.StatusTooManyRequests, "rate_limited", "Limite de consultas atingido. Tente novamente em instantes.")
	case errors.Is(err, ErrLookupBusy), errors.Is(err, context.DeadlineExceeded):
		writeError(httpContext, http.StatusServiceUnavailable, "availability_busy", "A consulta de horários está temporariamente indisponível. Tente novamente em instantes.")
	case errors.Is(err, ErrNotFound):
		writeError(httpContext, http.StatusNotFound, "not_found", "Disponibilidade não encontrada.")
	case errors.Is(err, entitlements.ErrScheduleUnavailable):
		writeError(httpContext, http.StatusForbidden, "schedule_unavailable", "A agenda deste estabelecimento está indisponível.")
	default:
		slog.Error("public_availability_query_failed", "request_id", httpserver.RequestID(httpContext))
		writeError(httpContext, http.StatusInternalServerError, "internal_error", "Não foi possível consultar os horários disponíveis.")
	}
}

func writeError(httpContext *gin.Context, status int, code, message string) {
	httpContext.JSON(status, api.ErrorResponse{Code: code, Message: message, RequestId: httpserver.RequestID(httpContext)})
}
