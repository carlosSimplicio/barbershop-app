//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	db "barbershop-app/backend/db/generated"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type serviceCommissionRecord struct {
	Commission        json.RawMessage      `json:"commission"`
	DefaultCommission commissionRuleRecord `json:"default_commission"`
	CanWrite          *bool                `json:"can_write"`
}

func assertServiceCommission(t *testing.T, response *http.Response, overrideType string, overrideValue int64, defaultType string, defaultValue int64, canWrite bool) {
	t.Helper()
	assertStatus(t, response, http.StatusOK)
	if response.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("commission response must be no-store")
	}
	var record serviceCommissionRecord
	decodeJSON(t, response, &record)
	if record.CanWrite == nil || *record.CanWrite != canWrite {
		t.Fatalf("can_write=%v, want %t", record.CanWrite, canWrite)
	}
	assertCommissionRule(t, record.DefaultCommission, defaultType, defaultValue)
	if overrideType == "" {
		if string(record.Commission) != "null" {
			t.Fatal("inherited commission must be present as null")
		}
		return
	}
	var override commissionRuleRecord
	if err := json.Unmarshal(record.Commission, &override); err != nil {
		t.Fatal(err)
	}
	assertCommissionRule(t, override, overrideType, overrideValue)
}

func serviceCommissionPath(professionalID, serviceID string) string {
	return "/api/v1/professionals/" + professionalID + "/services/" + serviceID + "/commission"
}

func TestGetServiceCommissionReadsInheritanceAndExplicitZeroAfterReassociation(t *testing.T) {
	app := newTestApplication(t)
	id := createManagementProfessional(t, app)
	offering := createCatalogOffering(t, app, "Corte", 1250)
	path := serviceCommissionPath(id, offering.ID)
	assertStatus(t, app.request(t, http.MethodGet, path, nil), http.StatusNotFound)
	setProfessionalPair(t, app, id, offering.ID, true)
	assertServiceCommission(t, app.request(t, http.MethodGet, path, nil), "", 0, "percentage", 0, true)

	defaultPath := "/api/v1/professionals/" + id + "/commission"
	assertDefaultCommission(t, app.request(t, http.MethodPut, defaultPath, commissionBody("fixed", "amount_cents", 1800)), "fixed", 1800, true)
	assertServiceCommission(t, app.request(t, http.MethodGet, path, nil), "", 0, "fixed", 1800, true)
	assertServiceCommission(t, app.request(t, http.MethodPut, path, commissionBody("percentage", "rate_basis_points", 0)), "percentage", 0, "fixed", 1800, true)
	assertServiceCommission(t, app.request(t, http.MethodGet, path, nil), "percentage", 0, "fixed", 1800, true)

	assertStatus(t, app.request(t, http.MethodPut, "/api/v1/services/"+offering.ID+"/status", map[string]bool{"active": false}), http.StatusOK)
	deactivateManagementProfessional(t, app, id)
	assertServiceCommission(t, app.request(t, http.MethodGet, path, nil), "percentage", 0, "fixed", 1800, true)
	setProfessionalPair(t, app, id, offering.ID, false)
	response := app.request(t, http.MethodGet, path, nil)
	assertStatus(t, response, http.StatusNotFound)
	assertCommissionError(t, response, "not_found")
	setProfessionalPair(t, app, id, offering.ID, true)
	expireCatalogTrial(t)
	assertServiceCommission(t, app.request(t, http.MethodGet, path, nil), "percentage", 0, "fixed", 1800, false)
}

func TestGetServiceCommissionRequiresOwnerAndHidesForeignPairs(t *testing.T) {
	app := newTestApplication(t)
	id := createManagementProfessional(t, app)
	offering := createCatalogOffering(t, app, "Corte", 1250)
	path := serviceCommissionPath(id, offering.ID)
	setProfessionalPair(t, app, id, offering.ID, true)
	otherOwner := independentClient(t, app)
	assertStatus(t, otherOwner.request(t, http.MethodGet, path, nil), http.StatusUnauthorized)
	other := defaultOwnerRegistration()
	other.Email = "other@example.test"
	other.Slug = "other-salon"
	registerAndConfirmOwner(t, otherOwner, other)
	for _, missing := range []string{path, serviceCommissionPath(id, uuid.NewString())} {
		response := otherOwner.request(t, http.MethodGet, missing, nil)
		assertStatus(t, response, http.StatusNotFound)
		assertCommissionError(t, response, "not_found")
	}

	professional := independentClient(t, app)
	loginProfessional(t, professional)
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/password/change", map[string]string{"new_password": "senha-definitiva"}), http.StatusNoContent)
	assertStatus(t, professional.request(t, http.MethodGet, path, nil), http.StatusForbidden)
}

func TestPutServiceCommissionConfirmsRulesAndClearsToInheritance(t *testing.T) {
	app := newTestApplication(t)
	id := createManagementProfessional(t, app)
	offering := createCatalogOffering(t, app, "Corte", 1250)
	path := serviceCommissionPath(id, offering.ID)
	inherit := map[string]any{"commission": nil}
	zero := commissionBody("percentage", "rate_basis_points", 0)
	assertStatus(t, app.request(t, http.MethodPut, path, inherit), http.StatusNotFound)
	setProfessionalPair(t, app, id, offering.ID, true)
	assertDefaultCommission(t, app.request(t, http.MethodPut, "/api/v1/professionals/"+id+"/commission", commissionBody("percentage", "rate_basis_points", 1250)), "percentage", 1250, true)

	response := app.request(t, http.MethodPut, path, map[string]any{})
	assertStatus(t, response, http.StatusBadRequest)
	assertCommissionError(t, response, "validation_failed")
	assertStatus(t, catalogRawRequest(t, app, http.MethodPut, path, zero, trustedOrigin, false, true), http.StatusForbidden)
	assertStatus(t, catalogRawRequest(t, app, http.MethodPut, path, zero, "https://other.example.test", true, true), http.StatusForbidden)
	assertServiceCommission(t, app.request(t, http.MethodGet, path, nil), "", 0, "percentage", 1250, true)

	original := readProfessionalPair(t, id, offering.ID)
	assertServiceCommission(t, app.request(t, http.MethodPut, path, zero), "percentage", 0, "percentage", 1250, true)
	updated := readProfessionalPair(t, id, offering.ID)
	assertServiceCommission(t, app.request(t, http.MethodPut, path, zero), "percentage", 0, "percentage", 1250, true)
	if readProfessionalPair(t, id, offering.ID) != updated {
		t.Fatal("repeating the same rule rewrote the association")
	}
	fixed := commissionBody("fixed", "amount_cents", 2500)
	assertServiceCommission(t, app.request(t, http.MethodPut, path, fixed), "fixed", 2500, "percentage", 1250, true)
	assertServiceCommission(t, app.request(t, http.MethodPut, path, inherit), "", 0, "percentage", 1250, true)
	assertServiceCommission(t, app.request(t, http.MethodGet, path, nil), "", 0, "percentage", 1250, true)
	final := readProfessionalPair(t, id, offering.ID)
	if final.ID != original.ID || final.Active != original.Active || !final.CreatedAt.Equal(original.CreatedAt) || !final.UpdatedAt.Equal(original.UpdatedAt) {
		t.Fatal("commission changed association identity, status or transition dates")
	}
	page := getProfessionalServicesPage(t, app, "/api/v1/professionals/"+id+"/services")
	if len(page.Items) != 1 || page.Items[0].offeringRecord != offering || !page.Items[0].Associated {
		t.Fatal("commission changed the associated catalog entry")
	}
	var started bool
	if err := integrationPool.QueryRow(t.Context(), `SELECT operational_data_started_at IS NOT NULL FROM establishments WHERE id=(SELECT establishment_id FROM users WHERE id=$1)`, id).Scan(&started); err != nil || started {
		t.Fatalf("commission changed operational marker: started=%v err=%v", started, err)
	}

	expireCatalogTrial(t)
	response = app.request(t, http.MethodPut, path, fixed)
	assertStatus(t, response, http.StatusForbidden)
	assertCommissionError(t, response, "read_only")
	assertServiceCommission(t, app.request(t, http.MethodGet, path, nil), "", 0, "percentage", 1250, false)
}

func TestPutServiceCommissionWaitingOnRemovalCannotWriteOrReactivate(t *testing.T) {
	app := newTestApplication(t)
	id := createManagementProfessional(t, app)
	offering := createCatalogOffering(t, app, "Corte", 1250)
	path := serviceCommissionPath(id, offering.ID)
	setProfessionalPair(t, app, id, offering.ID, true)
	assertServiceCommission(t, app.request(t, http.MethodPut, path, commissionBody("fixed", "amount_cents", 42)), "fixed", 42, "percentage", 0, true)
	original := readProfessionalPair(t, id, offering.ID)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	transaction, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer transaction.Rollback(t.Context())
	var tenant pgtype.UUID
	if err := transaction.QueryRow(ctx, `SELECT establishment_id FROM professional_services WHERE id=$1 FOR UPDATE`, original.ID).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPut, app.server.URL+path, strings.NewReader(`{"commission":null}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", trustedOrigin)
	request.Header.Set("X-CSRF-Token", app.cookie(t, csrfCookieName).Value)
	type result struct {
		response *http.Response
		err      error
	}
	done := make(chan result, 1)
	go func() {
		response, err := app.client.Do(request)
		done <- result{response, err}
	}()
	waitForBlockedDatabaseQuery(t, ctx, "LockProfessionalServiceCommission")
	active, err := db.New(transaction).SetProfessionalOffering(ctx, db.SetProfessionalOfferingParams{
		EstablishmentID: tenant,
		ProfessionalID:  pgtype.UUID{Bytes: uuid.MustParse(id), Valid: true},
		ServiceID:       pgtype.UUID{Bytes: uuid.MustParse(offering.ID), Valid: true},
		Associated:      false,
	})
	if err != nil || active {
		t.Fatalf("remove association: active=%v err=%v", active, err)
	}
	if err := transaction.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case outcome := <-done:
		if outcome.err != nil {
			t.Fatal(outcome.err)
		}
		assertStatus(t, outcome.response, http.StatusNotFound)
		assertCommissionError(t, outcome.response, "not_found")
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if pair := readProfessionalPair(t, id, offering.ID); pair.Active || pair.ID != original.ID {
		t.Fatal("commission update reactivated or replaced the removed link")
	}
	setProfessionalPair(t, app, id, offering.ID, true)
	assertServiceCommission(t, app.request(t, http.MethodGet, path, nil), "fixed", 42, "percentage", 0, true)
}
