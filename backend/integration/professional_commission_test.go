//go:build integration

package integration_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
)

type commissionRuleRecord struct {
	Type            string `json:"type"`
	RateBasisPoints *int64 `json:"rate_basis_points"`
	AmountCents     *int64 `json:"amount_cents"`
}

type defaultCommissionRecord struct {
	Commission commissionRuleRecord `json:"commission"`
	CanWrite   *bool                `json:"can_write"`
}

func assertDefaultCommission(t *testing.T, response *http.Response, ruleType string, value int64, canWrite bool) {
	t.Helper()
	assertStatus(t, response, http.StatusOK)
	if response.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("commission response must be no-store")
	}
	var record defaultCommissionRecord
	decodeJSON(t, response, &record)
	if record.CanWrite == nil || *record.CanWrite != canWrite {
		t.Fatalf("can_write=%v, want %t", record.CanWrite, canWrite)
	}
	assertCommissionRule(t, record.Commission, ruleType, value)
}

func assertCommissionRule(t *testing.T, rule commissionRuleRecord, ruleType string, value int64) {
	t.Helper()
	unit, otherUnit := rule.RateBasisPoints, rule.AmountCents
	if ruleType == "fixed" {
		unit, otherUnit = otherUnit, unit
	}
	if rule.Type != ruleType || unit == nil || *unit != value || otherUnit != nil {
		t.Fatalf("unexpected commission rule: %+v, want %s %d", rule, ruleType, value)
	}
}

func TestGetDefaultCommissionReadsInactiveProfessionalsAfterTrialExpiration(t *testing.T) {
	app := newTestApplication(t)
	id := createManagementProfessional(t, app)
	path := "/api/v1/professionals/" + id + "/commission"

	assertDefaultCommission(t, app.request(t, http.MethodGet, path, nil), "percentage", 0, true)
	deactivateManagementProfessional(t, app, id)
	assertDefaultCommission(t, app.request(t, http.MethodGet, path, nil), "percentage", 0, true)
	expireCatalogTrial(t)
	assertDefaultCommission(t, app.request(t, http.MethodGet, path, nil), "percentage", 0, false)
}

func TestGetDefaultCommissionRequiresOwnerAndHidesForeignProfessional(t *testing.T) {
	app := newTestApplication(t)
	basePath := "/api/v1/professionals/"
	missingPath := basePath + uuid.NewString() + "/commission"
	assertStatus(t, app.request(t, http.MethodGet, missingPath, nil), http.StatusUnauthorized)
	id := createManagementProfessional(t, app)
	path := basePath + id + "/commission"

	other := defaultOwnerRegistration()
	other.Email = "other@example.test"
	other.Slug = "other-salon"
	registerAndConfirmOwner(t, app, other)
	for _, target := range []string{missingPath, path} {
		response := app.request(t, http.MethodGet, target, nil)
		assertStatus(t, response, http.StatusNotFound)
		var failure struct{ Code string }
		decodeJSON(t, response, &failure)
		if failure.Code != "professional_not_found" {
			t.Fatalf("unexpected not-found code: %q", failure.Code)
		}
	}

	loginProfessional(t, app)
	assertStatus(t, app.request(t, http.MethodPost, "/api/v1/auth/password/change", map[string]string{"new_password": "senha-definitiva"}), http.StatusNoContent)
	assertStatus(t, app.request(t, http.MethodGet, path, nil), http.StatusForbidden)
}
