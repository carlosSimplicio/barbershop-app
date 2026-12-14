//go:build integration

package integration_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func subscriptionAutoRenewalPath(id uuid.UUID) string {
	return subscriptionCheckoutPath + "/" + id.String() + "/auto-renewal"
}

func setSubscriptionAutoRenewal(t *testing.T, owner *testApplication, purchase subscriptionPurchase, enabled bool) subscriptionOverviewResult {
	t.Helper()
	response := owner.request(t, http.MethodPut, subscriptionAutoRenewalPath(purchase.SubscriptionID),
		map[string]any{"expected_period_id": purchase.PeriodID, "auto_renew": enabled})
	assertStatus(t, response, http.StatusOK)
	assertAvailabilityNoStore(t, response)
	var overview subscriptionOverviewResult
	decodeJSON(t, response, &overview)
	return overview
}

func TestSubscriptionAutoRenewalCanBeCanceledAndResumedBeforeExpiry(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	purchase := purchaseSubscription(t, fixture.owner, subscriptionPrice(t, 1), uuid.New())
	path := subscriptionAutoRenewalPath(purchase.SubscriptionID)
	input := map[string]any{"expected_period_id": purchase.PeriodID, "auto_renew": false}
	foreignOwner := newNeighborOwner(t, fixture.owner)
	assertScheduleError(t, foreignOwner.request(t, http.MethodPut, path, input), http.StatusNotFound, "subscription_not_found")
	email := "renewal-staff@" + fixture.pair.slug + ".example.test"
	createServicesProfessional(t, fixture.owner, "Profissional fictício", email)
	staff := agendaProfessional(t, fixture.owner, email)
	assertScheduleError(t, staff.request(t, http.MethodPut, path, input), http.StatusForbidden, "forbidden")
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPut, fixture.owner.server.URL+path,
		strings.NewReader(`{"expected_period_id":"`+purchase.PeriodID.String()+`","auto_renew":false}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Origin", trustedOrigin)
	request.Header.Set("Content-Type", "application/json")
	response, err := fixture.owner.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	assertScheduleError(t, response, http.StatusForbidden, "csrf_failed")

	for range 2 {
		state := setSubscriptionAutoRenewal(t, fixture.owner, purchase, false)
		if state.Status != "cancellation_scheduled" || !state.CanResume || state.Subscription == nil ||
			!state.Subscription.CurrentEnd.Equal(purchase.EndsAt) || state.Subscription.NextRenewalAt != nil {
			t.Fatalf("cancel altered the paid period or kept renewal: %+v", state)
		}
	}
	stale := map[string]any{"expected_period_id": uuid.New(), "auto_renew": true}
	assertScheduleError(t, fixture.owner.request(t, http.MethodPut, path, stale), http.StatusConflict, "subscription_state_changed")
	resumed := setSubscriptionAutoRenewal(t, fixture.owner, purchase, true)
	if resumed.Status != "active" || !resumed.CanCancel || resumed.CanResume || resumed.Subscription.NextRenewalAt == nil ||
		!resumed.Subscription.NextRenewalAt.Equal(purchase.EndsAt) {
		t.Fatalf("unexpected resumed renewal: %+v", resumed)
	}
	fixture.clock.Store(purchase.EndsAt.Unix())
	canceled := setSubscriptionAutoRenewal(t, fixture.owner, purchase, false)
	if canceled.Status != "expired" || !canceled.CanSubscribe || canceled.CanResume || canceled.CanCancel {
		t.Fatalf("canceling overdue renewal should allow a new subscription: %+v", canceled)
	}
	input["auto_renew"] = true
	assertScheduleError(t, fixture.owner.request(t, http.MethodPut, path, input), http.StatusConflict, "subscription_state_changed")
	var changes int
	if err := integrationPool.QueryRow(t.Context(), "SELECT count(*) FROM subscription_auto_renewal_changes WHERE subscription_id = $1", purchase.SubscriptionID).Scan(&changes); err != nil || changes != 3 {
		t.Fatalf("repeated or refused changes wrote history: count=%d err=%v", changes, err)
	}
}
