package availability

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/platform/httpserver"
	"barbershop-app/backend/internal/platform/ratelimit"
	api "barbershop-app/backend/openapi/generated"

	"github.com/gin-gonic/gin"
)

const queryTimeout = 5 * time.Second

var errQueueFull = errors.New("public availability queue is full")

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

func (handler *Handler) Get(httpContext *gin.Context, slug string, params api.GetPublicEstablishmentAvailabilityParams) {
	httpContext.Header("Cache-Control", "no-store")
	values, err := url.ParseQuery(httpContext.Request.URL.RawQuery)
	serviceIDs, professionalIDs, dates := values["service_id"], values["professional_id"], values["date"]
	// Reject repeated scalars and UUID forms such as URNs that the generated binder may accept.
	if err != nil || len(serviceIDs) != 1 || len(professionalIDs) != 1 || len(dates) != 1 ||
		!strings.EqualFold(serviceIDs[0], params.ServiceId.String()) ||
		!strings.EqualFold(professionalIDs[0], params.ProfessionalId.String()) ||
		dates[0] != params.Date.Format(time.DateOnly) {
		httpserver.WriteQueryValidationError(httpContext, http.StatusBadRequest)
		return
	}
	query := Query{Slug: slug, ServiceID: params.ServiceId, ProfessionalID: params.ProfessionalId, Date: params.Date.Time}
	requestContext := httpContext.Request.Context()
	ctx, cancel := context.WithTimeout(requestContext, queryTimeout)
	defer cancel()
	day, err := handler.find(ctx, query, httpContext.ClientIP())
	if errors.Is(requestContext.Err(), context.Canceled) {
		return
	}
	if contextErr := ctx.Err(); contextErr != nil {
		err = contextErr
	}
	if err != nil {
		writeLookupError(httpContext, err)
		return
	}

	slots := make([]api.PublicAvailabilitySlot, 0, len(day.Slots))
	for _, slot := range day.Slots {
		slots = append(slots, api.PublicAvailabilitySlot{StartsAt: slot.StartsAt.UTC(), EndsAt: slot.EndsAt.UTC()})
	}
	httpContext.JSON(http.StatusOK, api.PublicAvailabilityResponse{Date: params.Date, TimeZone: day.TimeZone, Slots: slots})
}

func (handler *Handler) find(ctx context.Context, query Query, ip string) (Day, error) {
	select {
	case handler.pending <- struct{}{}:
		defer func() { <-handler.pending }()
	default:
		return Day{}, errQueueFull
	}

	select {
	case handler.inFlight <- struct{}{}:
		defer func() { <-handler.inFlight }()
	case <-ctx.Done():
		return Day{}, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return Day{}, err
	}
	return handler.finder.Find(ctx, query, ip)
}

func writeLookupError(httpContext *gin.Context, err error) {
	var rateError ratelimit.Error
	switch {
	case errors.As(err, &rateError):
		delay := max(1, int(math.Ceil(rateError.RetryAfter.Seconds())))
		httpContext.Header("Retry-After", strconv.Itoa(delay))
		writeError(httpContext, http.StatusTooManyRequests, "rate_limited", "Limite de consultas atingido. Tente novamente em instantes.")
	case errors.Is(err, errQueueFull), errors.Is(err, context.DeadlineExceeded):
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
