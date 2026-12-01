package availability

import (
	"context"
	"encoding/json"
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

		responses := make(chan int, 3)
		for range 2 {
			go func() { responses <- requestAvailability(handler, context.Background()).Code }()
		}
		synctest.Wait()
		queuedContext, cancelQueued := context.WithCancel(context.Background())
		queuedDone := make(chan struct{})
		go func() {
			requestAvailability(handler, queuedContext)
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

		go func() { responses <- requestAvailability(handler, context.Background()).Code }()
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

func TestHandlerRejectsWhenAvailabilityQueueIsFull(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		finder := dayFinderFunc(func(context.Context, Query, string) (Day, error) {
			<-release
			return Day{TimeZone: "UTC"}, nil
		})
		handler := NewHandler(finder, 2)
		responses := make(chan *httptest.ResponseRecorder, 2)
		for range 2 {
			go func() { responses <- requestAvailability(handler, context.Background()) }()
			synctest.Wait()
		}

		overflow := make(chan *httptest.ResponseRecorder, 1)
		go func() { overflow <- requestAvailability(handler, context.Background()) }()
		synctest.Wait()
		select {
		case response := <-overflow:
			assertAvailabilityBusy(t, response)
		default:
			t.Error("request waited after reaching the queue limit")
		}

		close(release)
		for range 2 {
			if response := <-responses; response.Code != http.StatusOK {
				t.Errorf("admitted query status = %d, want 200", response.Code)
			}
		}
	})
}

func TestHandlerTimesOutQueuedAndRunningAvailabilityQueries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		expired := make(chan error, 1)
		finder := dayFinderFunc(func(ctx context.Context, _ Query, _ string) (Day, error) {
			select {
			case <-ctx.Done():
				expired <- ctx.Err()
				<-release
				return Day{}, ctx.Err()
			case <-release:
				return Day{TimeZone: "UTC"}, nil
			}
		})
		handler := NewHandler(finder, 2)
		running := make(chan *httptest.ResponseRecorder, 1)
		waiting := make(chan *httptest.ResponseRecorder, 1)
		go func() { running <- requestAvailability(handler, context.Background()) }()
		synctest.Wait()
		go func() { waiting <- requestAvailability(handler, context.Background()) }()
		synctest.Wait()

		time.Sleep(5 * time.Second)
		synctest.Wait()
		select {
		case err := <-expired:
			if err != context.DeadlineExceeded {
				t.Errorf("lookup context error = %v, want deadline exceeded", err)
			}
		default:
			t.Error("running query context did not expire")
		}
		select {
		case response := <-waiting:
			assertAvailabilityBusy(t, response)
		default:
			t.Error("queued request did not time out")
		}
		// Unblock the finder after checking that the waiting request timed out on its own.
		release <- struct{}{}
		assertAvailabilityBusy(t, <-running)
	})
}

func requestAvailability(handler *Handler, ctx context.Context) *httptest.ResponseRecorder {
	id := uuid.MustParse("c2bb0aaf-550b-497d-b18e-e16e2404d80c")
	date := openapitypes.Date{Time: time.Date(2027, time.January, 4, 0, 0, 0, 0, time.UTC)}
	params := api.GetPublicEstablishmentAvailabilityParams{ServiceId: id, ProfessionalId: id, Date: date}
	values := url.Values{"service_id": {id.String()}, "professional_id": {id.String()}, "date": {date.String()}}
	response := httptest.NewRecorder()
	httpContext, _ := gin.CreateTestContext(response)
	httpContext.Request = httptest.NewRequestWithContext(ctx, http.MethodGet, "/?"+values.Encode(), nil)
	handler.Get(httpContext, "test-establishment", params)
	return response
}

func assertAvailabilityBusy(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	var body api.ErrorResponse
	err := json.Unmarshal(response.Body.Bytes(), &body)
	if response.Code != http.StatusServiceUnavailable || err != nil || body.Code != "availability_busy" {
		t.Errorf("response = %d %s, want 503 availability_busy", response.Code, response.Body)
	}
	if cache := response.Header().Get("Cache-Control"); cache != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cache)
	}
}
