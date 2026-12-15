//go:build integration

package integration_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSubscriptionEntitlementsRestoreAgendaAndPreserveDataWhenExpired(t *testing.T) {
	booking := newPublicBookingFixtureWithApplication(t, func(t *testing.T, clock func() time.Time) *testApplication {
		return newTestApplicationWithClocks(t, clock, clock)
	})
	confirmed := decodePublicAppointment(t, booking.post(t, booking.input))
	fixture := publicCancellationFixture{publicBookingFixture: booking, appointmentID: uuid.MustParse(confirmed["id"].(string))}
	professional := agendaProfessional(t, fixture.owner, "pro@"+fixture.pair.slug+".example.test")
	publicPath := "/api/v1/public/establishments/" + fixture.pair.slug
	optionsPath := publicPath + "/booking-options"
	expireAvailabilityTrialAt(t, fixture.pair, fixture.now)
	assertScheduleError(t, fixture.anonymous.request(t, http.MethodGet, optionsPath, nil), http.StatusForbidden, "schedule_unavailable")
	contract := purchaseSubscription(t, fixture.owner, subscriptionPrice(t, 1), uuid.New())
	assertStatus(t, fixture.anonymous.request(t, http.MethodGet, optionsPath, nil), http.StatusOK)
	assertStatus(t, fixture.anonymous.request(t, http.MethodGet, fixture.pair.path(fixture.now.Format(time.DateOnly)), nil), http.StatusOK)
	if !getProfessionalPage(t, fixture.owner, "/api/v1/professionals").CanWrite {
		t.Fatal("the owner should be able to write with a paid period")
	}
	const restoreWriteRight = `INSERT INTO subscription_plan_rights (plan_id, code)
		SELECT id, 'write' FROM subscription_plans WHERE code = 'complete' ON CONFLICT DO NOTHING`
	defer runLookupSQL(t, restoreWriteRight)
	runLookupSQL(t, "DELETE FROM subscription_plan_rights WHERE code = 'write'")
	if getProfessionalPage(t, fixture.owner, "/api/v1/professionals").CanWrite {
		t.Fatal("the paid plan should grant only rights assigned in the catalog")
	}
	assertStatus(t, fixture.anonymous.request(t, http.MethodGet, optionsPath, nil), http.StatusOK)
	runLookupSQL(t, restoreWriteRight)
	createCatalogOffering(t, fixture.owner, "Serviço durante a assinatura", 1800)
	weeklyPath := "/api/v1/professionals/" + fixture.pair.professionalID + "/weekly-schedule"
	week := map[string]any{"periods": []map[string]any{{"weekday": 1, "start_time": "09:00", "end_time": "12:00"}}}
	assertStatus(t, professional.request(t, http.MethodPut, weeklyPath, week), http.StatusOK)
	neighbor := newNeighborOwner(t, fixture.owner)
	neighborTenant := authenticatedEstablishmentID(t, neighbor)
	expireAvailabilityTrialAt(t, availabilityPair{establishmentID: neighborTenant}, fixture.now)
	if getProfessionalPage(t, neighbor, "/api/v1/professionals").CanWrite {
		t.Fatal("paid period granted rights to a different tenant")
	}
	setSubscriptionAutoRenewal(t, fixture.owner, contract, false)
	end := fixture.now.Add(5 * time.Minute)
	runLookupSQL(t, "UPDATE subscription_periods SET ends_at = $2 WHERE id = $1", contract.PeriodID, end)
	fixture.clock.Store(end.Unix())
	if getProfessionalPage(t, fixture.owner, "/api/v1/professionals").CanWrite {
		t.Fatal("paid access remained writable at its exclusive end")
	}
	assertScheduleError(t, professional.request(t, http.MethodPut, weeklyPath, week), http.StatusForbidden, "read_only")
	assertScheduleError(t, fixture.anonymous.request(t, http.MethodGet, optionsPath, nil), http.StatusForbidden, "schedule_unavailable")
	assertStatus(t, fixture.anonymous.request(t, http.MethodGet, publicPath, nil), http.StatusOK)
	assertLookupIDs(t, readLookupPage(t, fixture.anonymous.request(t, http.MethodPost, lookupPath(fixture.pair.slug), lookupBody("+551100000000", ""))).Appointments,
		[]uuid.UUID{fixture.appointmentID})
	assertScheduleError(t, fixture.cancel(t), http.StatusForbidden, "schedule_unavailable")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, operationalCancellationPath(fixture.appointmentID),
		map[string]string{"version": "0", "reason": "Solicitação confirmada"}), http.StatusForbidden, "read_only")
	assertBlockImpactAppointment(t, fixture.appointmentID, "scheduled", 0)
	purchaseSubscription(t, fixture.owner, subscriptionPrice(t, 12), uuid.New())
	assertStatus(t, fixture.anonymous.request(t, http.MethodGet, optionsPath, nil), http.StatusOK)
	assertBlockImpactAppointment(t, fixture.appointmentID, "scheduled", 0)
	assertStatus(t, fixture.cancel(t), http.StatusNoContent)
}

func TestSubscriptionEntitlementsKeepPreviousPeriodWhileLatestIsFuture(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	optionsPath := "/api/v1/public/establishments/" + fixture.pair.slug + "/booking-options"
	expireAvailabilityTrialAt(t, fixture.pair, fixture.now)
	contract := purchaseSubscription(t, fixture.owner, subscriptionPrice(t, 1), uuid.New())
	fixture.clock.Store(contract.EndsAt.Unix())
	assertRenewalBatch(t, newRenewalWorker(fixture, renewalMock("approve")), 1, 0, 0)
	fixture.clock.Store(contract.EndsAt.Add(-time.Second).Unix())
	assertStatus(t, fixture.anonymous.request(t, http.MethodGet, optionsPath, nil), http.StatusOK)
	if overview := readSubscriptionOverview(t, fixture.owner); !overview.CanWrite || overview.Status != "active" {
		t.Fatalf("commercial status must report the active paid access: %+v", overview)
	}
}
