package httpserver

import (
	"log/slog"
	"net/http"
	"strconv"
	"time"

	api "barbershop-app/backend/openapi/generated"

	"github.com/gin-gonic/gin"
)

func New(address string, logger *slog.Logger, handler api.ServerInterface, trustedProxies []string, middleware ...gin.HandlerFunc) *http.Server {
	router := gin.New()
	if err := router.SetTrustedProxies(trustedProxies); err != nil {
		panic("configure trusted proxies: " + err.Error())
	}
	router.Use(RequestContext(), AccessLog(logger), Recovery(logger), publicAvailabilityCacheControl)
	router.Use(middleware...)
	api.RegisterHandlersWithOptions(router, handler, api.GinServerOptions{
		BaseURL: "/api/v1",
		ErrorHandler: func(httpContext *gin.Context, _ error, status int) {
			WriteQueryValidationError(httpContext, status)
		},
	})

	return &http.Server{
		Addr:              address,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}

func publicAvailabilityCacheControl(httpContext *gin.Context) {
	if httpContext.FullPath() == "/api/v1/public/establishments/:slug/availability" {
		httpContext.Header("Cache-Control", "no-store")
	}
}

func WriteQueryValidationError(httpContext *gin.Context, status int) {
	fields := []api.FieldError{{Field: "query", Code: "invalid_query", Message: "Verifique os parâmetros informados."}}
	httpContext.JSON(status, api.ErrorResponse{
		Code: "validation_failed", Message: "Verifique os parâmetros informados.", RequestId: RequestID(httpContext), Fields: &fields,
	})
}

func SetRetryAfter(httpContext *gin.Context, delay time.Duration) {
	seconds := int64(delay / time.Second)
	if delay%time.Second > 0 {
		seconds++
	}
	httpContext.Header("Retry-After", strconv.FormatInt(max(1, seconds), 10))
}
