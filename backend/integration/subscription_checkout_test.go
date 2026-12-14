//go:build integration

package integration_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

const subscriptionCheckoutPath = "/api/v1/subscriptions"

type subscriptionPurchase struct {
	SubscriptionID uuid.UUID `json:"subscription_id"`
	PeriodID       uuid.UUID `json:"period_id"`
	PriceID        uuid.UUID `json:"price_id"`
	StartsAt       time.Time `json:"starts_at"`
	EndsAt         time.Time `json:"ends_at"`
	AmountCents    int64     `json:"amount_cents"`
	IntervalMonths int32     `json:"interval_months"`
}

func subscriptionPrice(t *testing.T, months int) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := integrationPool.QueryRow(t.Context(), `SELECT price.id FROM subscription_plan_prices price
		JOIN subscription_plan_options opt ON opt.id = price.option_id WHERE opt.interval_months = $1 AND price.current`, months).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func purchaseSubscription(t *testing.T, owner *testApplication, priceID, key uuid.UUID) subscriptionPurchase {
	t.Helper()
	response := owner.request(t, http.MethodPost, subscriptionCheckoutPath, map[string]uuid.UUID{"price_id": priceID, "operation_key": key})
	assertStatus(t, response, http.StatusCreated)
	assertAvailabilityNoStore(t, response)
	var purchase subscriptionPurchase
	decodeJSON(t, response, &purchase)
	return purchase
}

func TestSubscriptionCheckoutPersistsAgreedTermsAndIsIdempotent(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	monthly, annual, key := subscriptionPrice(t, 1), subscriptionPrice(t, 12), uuid.New()
	other := newNeighborOwner(t, fixture.owner)
	trialStart := fixture.now.Add(-time.Hour)
	trialEnd := trialStart.Add(14 * 24 * time.Hour)
	runLookupSQL(t, `UPDATE establishment_trials AS trial SET starts_at = $1, ends_at = $2
		FROM establishments AS establishment WHERE trial.establishment_id = establishment.id AND establishment.slug = 'despesas-vizinho'`, trialStart, trialEnd)
	email := "billing-staff@" + fixture.pair.slug + ".example.test"
	createServicesProfessional(t, fixture.owner, "Profissional fictício", email)
	staff := agendaProfessional(t, fixture.owner, email)
	input := map[string]uuid.UUID{"price_id": monthly, "operation_key": key}
	assertScheduleError(t, staff.request(t, http.MethodPost, subscriptionCheckoutPath, input), http.StatusForbidden, "forbidden")
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, fixture.owner.server.URL+subscriptionCheckoutPath,
		strings.NewReader(`{"price_id":"`+monthly.String()+`","operation_key":"`+key.String()+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Origin", trustedOrigin)
	request.Header.Set("Content-Type", "application/json")
	noCSRF, err := fixture.owner.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer noCSRF.Body.Close()
	assertScheduleError(t, noCSRF, http.StatusForbidden, "csrf_failed")
	expireAvailabilityTrialAt(t, fixture.pair, fixture.now)
	initial := purchaseSubscription(t, fixture.owner, monthly, key)
	if initial.SubscriptionID == uuid.Nil || initial.PeriodID == uuid.Nil || initial.PriceID != monthly ||
		initial.AmountCents != 2000 || initial.IntervalMonths != 1 || !initial.StartsAt.Equal(fixture.now) || !initial.EndsAt.Equal(fixture.now.AddDate(0, 1, 0)) {
		t.Fatalf("unexpected monthly purchase: %+v", initial)
	}
	yearly := purchaseSubscription(t, other, annual, key)
	if yearly.SubscriptionID == initial.SubscriptionID || yearly.PriceID != annual || yearly.AmountCents != 20000 ||
		yearly.IntervalMonths != 12 || !yearly.EndsAt.Equal(fixture.now.AddDate(1, 0, 0)) {
		t.Fatalf("unexpected yearly purchase with same key in another establishment: %+v", yearly)
	}
	var storedTrialStart, storedTrialEnd time.Time
	if err := integrationPool.QueryRow(t.Context(), `SELECT trial.starts_at, trial.ends_at FROM establishment_trials AS trial
		JOIN subscriptions AS contract ON contract.establishment_id = trial.establishment_id WHERE contract.id = $1`, yearly.SubscriptionID).
		Scan(&storedTrialStart, &storedTrialEnd); err != nil || !storedTrialStart.Equal(trialStart) || !storedTrialEnd.Equal(trialEnd) {
		t.Fatalf("purchase changed the active trial: %v - %v, error: %v", storedTrialStart, storedTrialEnd, err)
	}
	defer runLookupSQL(t, "UPDATE subscription_plan_prices SET current = true WHERE id = $1", monthly)
	runLookupSQL(t, "UPDATE subscription_plan_prices SET current = false WHERE id = $1", monthly)
	if replay := purchaseSubscription(t, fixture.owner, monthly, key); replay != initial {
		t.Fatalf("replay differs from purchase: %+v vs %+v", replay, initial)
	}
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, subscriptionCheckoutPath,
		map[string]uuid.UUID{"price_id": annual, "operation_key": key}), http.StatusConflict, "idempotency_conflict")
	third := independentClient(t, fixture.owner)
	registration := defaultOwnerRegistration()
	registration.Slug, registration.Email = "assinatura-outro", "assinatura-outro@example.test"
	registerAndConfirmOwner(t, third, registration)
	assertScheduleError(t, third.request(t, http.MethodPost, subscriptionCheckoutPath, input), http.StatusConflict, "subscription_price_changed")
	var periods, approvals int
	if err := integrationPool.QueryRow(t.Context(), `SELECT
		(SELECT count(*) FROM subscription_periods), (SELECT count(*) FROM subscription_charge_attempts WHERE decision = 'approved')`).Scan(&periods, &approvals); err != nil || periods != 2 || approvals != 2 {
		t.Fatalf("subscriptions must persist one approval and period per purchase: periods=%d approvals=%d err=%v", periods, approvals, err)
	}
	runLookupSQL(t, "UPDATE subscriptions SET auto_renew = false, next_attempt_at = NULL WHERE id = $1", initial.SubscriptionID)
	fixture.clock.Store(initial.EndsAt.Unix())
	reactivated := purchaseSubscription(t, fixture.owner, annual, uuid.New())
	if reactivated.SubscriptionID == initial.SubscriptionID || !reactivated.StartsAt.Equal(initial.EndsAt) || reactivated.PriceID != annual {
		t.Fatalf("unexpected reactivation: %+v", reactivated)
	}
}

func TestSubscriptionCheckoutSerializesConcurrentPurchases(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	monthly, annual := subscriptionPrice(t, 1), subscriptionPrice(t, 12)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	transaction, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer transaction.Rollback(context.Background())
	if _, err := transaction.Exec(ctx, "SELECT id FROM establishments WHERE id = $1 FOR NO KEY UPDATE", fixture.pair.establishmentID); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	responses := make(chan int, 2)
	var callers sync.WaitGroup
	for _, price := range []uuid.UUID{monthly, annual} {
		callers.Go(func() {
			<-start
			response := fixture.owner.request(t, http.MethodPost, subscriptionCheckoutPath,
				map[string]uuid.UUID{"price_id": price, "operation_key": uuid.New()})
			responses <- response.StatusCode
		})
	}
	close(start)
	waitForBlockedDatabaseQueryCount(t, ctx, "LockSubscriptionEstablishment", 2)
	if err := transaction.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	callers.Wait()
	first, second := <-responses, <-responses
	if min(first, second) != http.StatusCreated || max(first, second) != http.StatusConflict {
		t.Fatalf("concurrent purchases returned %d, %d", first, second)
	}
}

func TestSubscriptionCheckoutRejectsAmbiguousFields(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	price := subscriptionPrice(t, 1).String()
	key := uuid.NewString()
	for _, body := range []string{
		`{"Price_ID":"` + price + `","operation_key":"` + key + `"}`,
		`{"price_id":null,"price_id":"` + price + `","operation_key":"` + key + `"}`,
	} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, fixture.owner.server.URL+subscriptionCheckoutPath, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Origin", trustedOrigin)
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("X-CSRF-Token", fixture.owner.cookie(t, csrfCookieName).Value)
		response, err := fixture.owner.client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = response.Body.Close() })
		assertStatus(t, response, http.StatusBadRequest)
	}
}
