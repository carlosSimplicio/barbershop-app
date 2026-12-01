package httpserver

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestSetRetryAfterUsesPositiveWholeSeconds(t *testing.T) {
	for _, scenario := range []struct {
		delay time.Duration
		want  string
	}{
		{0, "1"},
		{200 * time.Millisecond, "1"},
		{1250 * time.Millisecond, "2"},
		{time.Minute, "60"},
	} {
		t.Run(scenario.delay.String(), func(t *testing.T) {
			response := httptest.NewRecorder()
			httpContext, _ := gin.CreateTestContext(response)
			SetRetryAfter(httpContext, scenario.delay)
			if got := response.Header().Get("Retry-After"); got != scenario.want {
				t.Errorf("Retry-After = %q, want %q", got, scenario.want)
			}
		})
	}
}
