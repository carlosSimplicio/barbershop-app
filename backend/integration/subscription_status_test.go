//go:build integration

package integration_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
)

const subscriptionStatusPath = "/api/v1/subscription"

type subscriptionOverviewResult struct {
	Status       string `json:"status"`
	BillingMode  string `json:"billing_mode"`
	TimeZone     string `json:"time_zone"`
	CanSubscribe bool   `json:"can_subscribe"`
	CanCancel    bool   `json:"can_cancel"`
	CanResume    bool   `json:"can_resume"`
	CanWrite     bool   `json:"can_write"`
	Trial        *struct {
		Status string `json:"status"`
	} `json:"trial"`
	Subscription *struct {
		ID              uuid.UUID  `json:"id"`
		CurrentPeriodID uuid.UUID  `json:"current_period_id"`
		PriceID         uuid.UUID  `json:"price_id"`
		AmountCents     int64      `json:"amount_cents"`
		CurrentEnd      time.Time  `json:"current_period_end"`
		NextRenewalAt   *time.Time `json:"next_renewal_at"`
	} `json:"subscription"`
}

func readSubscriptionOverview(t *testing.T, owner *testApplication) subscriptionOverviewResult {
	t.Helper()
	response := owner.request(t, http.MethodGet, subscriptionStatusPath, nil)
	assertStatus(t, response, http.StatusOK)
	assertAvailabilityNoStore(t, response)
	var result subscriptionOverviewResult
	decodeJSON(t, response, &result)
	return result
}

func TestSubscriptionStatusReportsTrialAndLifecycleForOwner(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	email := "subscription-status@" + fixture.pair.slug + ".example.test"
	createServicesProfessional(t, fixture.owner, "Profissional fictício", email)
	staff := agendaProfessional(t, fixture.owner, email)
	assertScheduleError(t, staff.request(t, http.MethodGet, subscriptionStatusPath, nil), http.StatusForbidden, "forbidden")
	assertStatus(t, fixture.anonymous.request(t, http.MethodGet, subscriptionStatusPath, nil), http.StatusUnauthorized)
	initial := readSubscriptionOverview(t, fixture.owner)
	if initial.Status != "none" || initial.Trial == nil || initial.Trial.Status != "active" || initial.BillingMode != "simulated" ||
		initial.TimeZone != saoPauloScheduleZone || !initial.CanSubscribe || initial.CanCancel || initial.CanResume || initial.Subscription != nil {
		t.Fatalf("unexpected trial-only state: %+v", initial)
	}
	purchase := purchaseSubscription(t, fixture.owner, subscriptionPrice(t, 1), uuid.New())
	assertStatusFlags := func(expected string, subscribe, cancel, resume bool) subscriptionOverviewResult {
		t.Helper()
		result := readSubscriptionOverview(t, fixture.owner)
		if result.Status != expected || result.CanSubscribe != subscribe || result.CanCancel != cancel || result.CanResume != resume ||
			result.Subscription == nil || result.Subscription.ID != purchase.SubscriptionID || result.Subscription.CurrentPeriodID != purchase.PeriodID ||
			result.Subscription.PriceID != purchase.PriceID || !result.Subscription.CurrentEnd.Equal(purchase.EndsAt) || result.Subscription.AmountCents != 2000 {
			t.Fatalf("unexpected status, want %s: %+v", expected, result)
		}
		return result
	}
	active := assertStatusFlags("active", false, true, false)
	if active.Subscription.NextRenewalAt == nil || !active.Subscription.NextRenewalAt.Equal(purchase.EndsAt) {
		t.Fatalf("active period has unexpected next renewal: %+v", active.Subscription)
	}
	neighbor := newNeighborOwner(t, fixture.owner)
	if result := readSubscriptionOverview(t, neighbor); result.Status != "none" || result.Subscription != nil {
		t.Fatalf("foreign subscription leaked: %+v", result)
	}
	runLookupSQL(t, `UPDATE subscriptions SET auto_renew = false, next_attempt_at = NULL WHERE id = $1`, purchase.SubscriptionID)
	if canceled := assertStatusFlags("cancellation_scheduled", false, false, true); canceled.Subscription.NextRenewalAt != nil {
		t.Fatal("canceled subscription still has a renewal date")
	}
	fixture.clock.Store(purchase.EndsAt.Unix())
	assertStatusFlags("expired", true, false, false)
	runLookupSQL(t, `UPDATE subscriptions SET auto_renew = true, next_attempt_at = $2 WHERE id = $1`, purchase.SubscriptionID, purchase.EndsAt.Add(time.Minute))
	pending := assertStatusFlags("renewal_pending", false, true, false)
	if pending.Trial == nil || pending.Trial.Status != "expired" {
		t.Fatalf("the previous trial should remain expired: %+v", pending.Trial)
	}
	runLookupSQL(t, `UPDATE subscriptions SET auto_renew = false, next_attempt_at = NULL, closed_at = $2, close_reason = 'declined' WHERE id = $1`, purchase.SubscriptionID, purchase.EndsAt)
	assertStatusFlags("declined", true, false, false)
}
