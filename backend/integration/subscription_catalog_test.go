//go:build integration

package integration_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
)

const subscriptionPlansPath = "/api/v1/subscription-plans"

type subscriptionCatalogOption struct {
	PlanID      uuid.UUID `json:"plan_id"`
	PriceID     uuid.UUID `json:"price_id"`
	Interval    int       `json:"interval_months"`
	Currency    string    `json:"currency"`
	AmountCents int64     `json:"amount_cents"`
}

func TestSubscriptionCatalogListsCurrentPricesForOwnerWithExpiredAccess(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	email := "catalog-pro@" + fixture.pair.slug + ".example.test"
	createServicesProfessional(t, fixture.owner, "Profissional fictício", email)
	professional := agendaProfessional(t, fixture.owner, email)
	expireAvailabilityTrialAt(t, fixture.pair, fixture.now)

	readCatalog := func() []subscriptionCatalogOption {
		t.Helper()
		response := fixture.owner.request(t, http.MethodGet, subscriptionPlansPath, nil)
		assertStatus(t, response, http.StatusOK)
		assertAvailabilityNoStore(t, response)
		var result struct {
			Options []subscriptionCatalogOption `json:"options"`
		}
		decodeJSON(t, response, &result)
		return result.Options
	}
	options := readCatalog()
	if len(options) != 2 || options[0].Interval != 1 || options[0].AmountCents != 2000 ||
		options[1].Interval != 12 || options[1].AmountCents != 20000 || options[0].Currency != "BRL" ||
		options[1].Currency != "BRL" || options[0].PlanID == uuid.Nil || options[0].PlanID != options[1].PlanID ||
		options[0].PriceID == uuid.Nil || options[1].PriceID == uuid.Nil || options[0].PriceID == options[1].PriceID {
		t.Fatalf("unexpected catalog: %+v", options)
	}
	assertStatus(t, independentClient(t, fixture.owner).request(t, http.MethodGet, subscriptionPlansPath, nil), http.StatusUnauthorized)
	assertScheduleError(t, professional.request(t, http.MethodGet, subscriptionPlansPath, nil), http.StatusForbidden, "forbidden")

	// Publish a different version while retaining the original row in the database.
	oldPrice := options[0].PriceID
	newPrice := uuid.New()
	defer runLookupSQL(t, "UPDATE subscription_plan_prices SET current = true WHERE id = $1", oldPrice)
	defer runLookupSQL(t, "DELETE FROM subscription_plan_prices WHERE id = $1", newPrice)
	runLookupSQL(t, "UPDATE subscription_plan_prices SET current = false WHERE id = $1", oldPrice)
	runLookupSQL(t, `INSERT INTO subscription_plan_prices (id, option_id, version, currency, amount_cents, current)
		SELECT $2, option_id, version + 1, currency, 2500, true FROM subscription_plan_prices WHERE id = $1`, oldPrice, newPrice)
	options = readCatalog()
	if len(options) != 2 || options[0].PriceID != newPrice || options[0].AmountCents != 2500 {
		t.Fatalf("retired or missing price in catalog: %+v", options)
	}
}
