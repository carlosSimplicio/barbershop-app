package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestPublicAppointmentLookupOnlyExemptsTheExactPostRoute(t *testing.T) {
	const path = "/api/v1/public/establishments/demo/appointments/lookup"
	const route = "/api/v1/public/establishments/:slug/appointments/lookup"
	const origin = "https://app.example.test"
	router := gin.New()
	router.Use(NewMiddleware(nil, nil, nil, []string{origin}).Handle())
	router.Any(route, func(ctx *gin.Context) { ctx.Status(http.StatusOK) })
	for _, test := range []struct {
		method, path, origin string
		status               int
		cache                string
	}{
		{http.MethodPost, path, origin, http.StatusOK, "no-store"},
		{http.MethodPost, path, "", http.StatusForbidden, "no-store"},
		{http.MethodGet, path, origin, http.StatusUnauthorized, ""},
		{http.MethodPost, path + "/extra", origin, http.StatusUnauthorized, ""},
	} {
		request := httptest.NewRequest(test.method, test.path, nil)
		request.Header.Set("Origin", test.origin)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if cache := response.Header().Get("Cache-Control"); response.Code != test.status || cache != test.cache {
			t.Errorf("%s %s: got %d, cache %q; want %d, cache %q", test.method, test.path, response.Code, cache, test.status, test.cache)
		}
	}
}
