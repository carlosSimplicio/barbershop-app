//go:build integration

package integration_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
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
	if _, err := integrationPool.Exec(t.Context(), `UPDATE professional_services SET commission_rate_basis_points=0 WHERE professional_id=$1 AND service_id=$2`, id, offering.ID); err != nil {
		t.Fatal(err)
	}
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
