package availability

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	api "barbershop-app/backend/openapi/generated"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapitypes "github.com/oapi-codegen/runtime/types"
)

type dayFinderFunc func(context.Context, Query, string) (Day, error)

func (finder dayFinderFunc) Find(ctx context.Context, query Query, ip string) (Day, error) {
	return finder(ctx, query, ip)
}

func TestHandlerWaitsBeforeStartingAdditionalQueries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var entered atomic.Int32
		release := make(chan struct{})
		finder := dayFinderFunc(func(context.Context, Query, string) (Day, error) {
			entered.Add(1)
			<-release
			return Day{TimeZone: "UTC"}, nil
		})
		handler := NewHandler(finder, 4)
		id := uuid.MustParse("c2bb0aaf-550b-497d-b18e-e16e2404d80c")
		date := openapitypes.Date{Time: time.Date(2027, time.January, 4, 0, 0, 0, 0, time.UTC)}
		params := api.GetPublicEstablishmentAvailabilityParams{ServiceId: id, ProfessionalId: id, Date: date}
		values := url.Values{"service_id": {id.String()}, "professional_id": {id.String()}, "date": {date.String()}}
		request := func(ctx context.Context) int {
			response := httptest.NewRecorder()
			httpContext, _ := gin.CreateTestContext(response)
			httpContext.Request = httptest.NewRequestWithContext(ctx, http.MethodGet, "/?"+values.Encode(), nil)
			handler.Get(httpContext, "test-establishment", params)
			return response.Code
		}

		responses := make(chan int, 3)
		for range 2 {
			go func() { responses <- request(context.Background()) }()
		}
		synctest.Wait()
		queuedContext, cancelQueued := context.WithCancel(context.Background())
		queuedDone := make(chan struct{})
		go func() {
			request(queuedContext)
			close(queuedDone)
		}()
		synctest.Wait()
		if entered.Load() != 2 {
			t.Errorf("queries started while pool capacity was reserved = %d, want 2", entered.Load())
		}
		cancelQueued()
		synctest.Wait()
		select {
		case <-queuedDone:
		default:
			t.Error("cancelled request is still queued")
		}

		go func() { responses <- request(context.Background()) }()
		synctest.Wait()
		close(release)
		for range 3 {
			if status := <-responses; status != http.StatusOK {
				t.Errorf("admitted query status = %d, want 200", status)
			}
		}
		if entered.Load() != 3 {
			t.Errorf("queries started after releasing capacity = %d, want 3", entered.Load())
		}
	})
}
