//go:build integration

package integration_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"barbershop-app/backend/internal/subscriptions"

	"github.com/google/uuid"
)

func newRenewalWorker(fixture publicBookingFixture, gateway subscriptions.BillingGateway) *subscriptions.RenewalService {
	return subscriptions.NewRenewalService(subscriptions.NewPostgresStore(integrationPool), gateway,
		func() time.Time { return time.Unix(fixture.clock.Load(), 0).UTC() })
}

func renewalMock(scenario string) *subscriptions.MockGateway {
	return subscriptions.NewMockGateway(scenario, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func assertRenewalBatch(t *testing.T, worker *subscriptions.RenewalService, approved, retried, declined int) {
	t.Helper()
	result, err := worker.ProcessDue(t.Context())
	if err != nil || result.Approved != approved || result.Retried != retried || result.Declined != declined {
		t.Fatalf("unexpected renewal batch: %+v %v", result, err)
	}
}

func TestSubscriptionRenewalRetriesAfterRestartAndKeepsContractedPrice(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	price := subscriptionPrice(t, 1)
	purchase := purchaseSubscription(t, fixture.owner, price, uuid.New())
	defer runLookupSQL(t, "UPDATE subscription_plan_prices SET current = true WHERE id = $1", price)
	runLookupSQL(t, "UPDATE subscription_plan_prices SET current = false WHERE id = $1", price)
	worker := newRenewalWorker(fixture, renewalMock("retry_once"))
	fixture.clock.Store(purchase.EndsAt.Add(-time.Second).Unix())
	assertRenewalBatch(t, worker, 0, 0, 0)
	fixture.clock.Store(purchase.EndsAt.Unix())
	assertRenewalBatch(t, worker, 0, 1, 0)
	pending := readSubscriptionOverview(t, fixture.owner)
	if pending.Status != "renewal_pending" || pending.CanSubscribe || pending.Subscription == nil ||
		pending.Subscription.NextRenewalAt == nil || !pending.Subscription.NextRenewalAt.After(purchase.EndsAt) {
		t.Fatalf("missing retry schedule after expiration: %+v", pending)
	}
	assertRenewalBatch(t, worker, 0, 0, 0)
	fixture.clock.Store(pending.Subscription.NextRenewalAt.Unix())
	restarted := newRenewalWorker(fixture, renewalMock("retry_once"))
	assertRenewalBatch(t, restarted, 1, 0, 0)
	assertRenewalBatch(t, worker, 0, 0, 0)
	current := readSubscriptionOverview(t, fixture.owner)
	if current.Subscription == nil || current.Status != "active" || current.Subscription.CurrentPeriodID == purchase.PeriodID ||
		current.Subscription.AmountCents != 2000 || current.Subscription.PriceID != price ||
		!current.Subscription.CurrentEnd.Equal(pending.Subscription.NextRenewalAt.AddDate(0, 1, 0)) {
		t.Fatalf("renewal lost the contracted price or started at the wrong time: %+v", current)
	}
	var cycleCount, renewalAttempts int
	if err := integrationPool.QueryRow(t.Context(), `SELECT count(DISTINCT op.id), count(attempt.attempt_number)
		FROM subscription_operations AS op JOIN subscription_charge_attempts AS attempt ON attempt.operation_id = op.id
		WHERE op.subscription_id = $1 AND op.kind = 'renewal'`, purchase.SubscriptionID).Scan(&cycleCount, &renewalAttempts); err != nil || cycleCount != 1 || renewalAttempts != 2 {
		t.Fatalf("restarting produced extra cycles or lost an attempt: %d/%d, %v", cycleCount, renewalAttempts, err)
	}
}

func TestSubscriptionRenewalStopsAfterDeclineOrPendingCancellation(t *testing.T) {
	for _, scenario := range []string{"decline", "retry_once"} {
		t.Run(scenario, func(t *testing.T) {
			fixture := newPublicBookingFixture(t)
			purchase := purchaseSubscription(t, fixture.owner, subscriptionPrice(t, 1), uuid.New())
			worker := newRenewalWorker(fixture, renewalMock(scenario))
			fixture.clock.Store(purchase.EndsAt.Unix())
			if scenario == "decline" {
				assertRenewalBatch(t, worker, 0, 0, 1)
				if state := readSubscriptionOverview(t, fixture.owner); state.Status != "declined" || !state.CanSubscribe {
					t.Fatalf("definitive refusal did not allow a new purchase: %+v", state)
				}
			} else {
				assertRenewalBatch(t, worker, 0, 1, 0)
				setSubscriptionAutoRenewal(t, fixture.owner, purchase, false)
			}
			fixture.clock.Store(purchase.EndsAt.Add(48 * time.Hour).Unix())
			assertRenewalBatch(t, worker, 0, 0, 0)
			newPurchase := purchaseSubscription(t, fixture.owner, subscriptionPrice(t, 12), uuid.New())
			if newPurchase.SubscriptionID == purchase.SubscriptionID || !newPurchase.StartsAt.Equal(purchase.EndsAt.Add(48*time.Hour)) {
				t.Fatalf("new purchase after expiration did not start a fresh contract: %+v", newPurchase)
			}
		})
	}
}

type blockedRenewalGateway struct {
	entered chan struct{}
	release chan struct{}
}

func (gateway blockedRenewalGateway) Charge(ctx context.Context, _ subscriptions.ChargeRequest) (subscriptions.ChargeDecision, error) {
	close(gateway.entered)
	select {
	case <-gateway.release:
		return subscriptions.ChargeApproved, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func TestSubscriptionRenewalSerializesWorkerAndCancellation(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	purchase := purchaseSubscription(t, fixture.owner, subscriptionPrice(t, 1), uuid.New())
	fixture.clock.Store(purchase.EndsAt.Unix())
	gateway := blockedRenewalGateway{entered: make(chan struct{}), release: make(chan struct{})}
	first := newRenewalWorker(fixture, gateway)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	type workerResult struct {
		batch subscriptions.RenewalBatch
		err   error
	}
	workerDone := make(chan workerResult, 1)
	go func() {
		batch, err := first.ProcessDue(ctx)
		workerDone <- workerResult{batch: batch, err: err}
	}()
	select {
	case <-gateway.entered:
	case <-ctx.Done():
		t.Fatal("worker did not reach the gateway")
	}
	assertRenewalBatch(t, newRenewalWorker(fixture, renewalMock("approve")), 0, 0, 0)
	ownerDone := make(chan *http.Response, 1)
	go func() {
		ownerDone <- fixture.owner.request(t, http.MethodPut, subscriptionAutoRenewalPath(purchase.SubscriptionID),
			map[string]any{"expected_period_id": purchase.PeriodID, "auto_renew": false})
	}()
	waitForBlockedDatabaseQuery(t, ctx, "LockSubscriptionForRenewalChange")
	close(gateway.release)
	result := <-workerDone
	if result.err != nil || result.batch.Approved != 1 {
		t.Fatalf("worker could not renew: %+v", result)
	}
	assertScheduleError(t, <-ownerDone, http.StatusConflict, "subscription_state_changed")
	state := readSubscriptionOverview(t, fixture.owner)
	if state.Status != "active" || state.Subscription == nil || !state.Subscription.CurrentEnd.Equal(purchase.EndsAt.AddDate(0, 1, 0)) {
		t.Fatalf("the obsolete cancellation altered the renewed contract: %+v", state)
	}
}
