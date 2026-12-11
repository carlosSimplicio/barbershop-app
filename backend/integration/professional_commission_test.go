//go:build integration

package integration_test

import (
	"encoding/json"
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

func TestPutDefaultCommissionPersistsRuleWithoutChangingTheProfile(t *testing.T) {
	app := newTestApplication(t)
	id := createManagementProfessional(t, app)
	deactivateManagementProfessional(t, app, id)
	profilePath := "/api/v1/professionals/" + id
	path := profilePath + "/commission"
	before := readProfessionalSecurityState(t, id)

	percentage := commissionBody("percentage", "rate_basis_points", 1250)
	assertDefaultCommission(t, app.request(t, http.MethodPut, path, percentage), "percentage", 1250, true)
	assertDefaultCommission(t, app.request(t, http.MethodGet, path, nil), "percentage", 1250, true)

	const fixedAmount int64 = 9_007_199_254_740_991
	fixed := commissionBody("fixed", "amount_cents", fixedAmount)
	assertDefaultCommission(t, app.request(t, http.MethodPut, path, fixed), "fixed", fixedAmount, true)
	assertDefaultCommission(t, app.request(t, http.MethodPut, path, fixed), "fixed", fixedAmount, true)
	if readProfessionalSecurityState(t, id) != before {
		t.Fatal("commission changed professional identity, name, status or credentials")
	}

	assertStatus(t, app.request(t, http.MethodPatch, profilePath, map[string]string{"name": "Bia"}), http.StatusOK)
	assertDefaultCommission(t, app.request(t, http.MethodGet, path, nil), "fixed", fixedAmount, true)
}

func TestPutDefaultCommissionRejectsMalformedUnauthorizedAndReadOnlyRequests(t *testing.T) {
	app := newTestApplication(t)
	id := createManagementProfessional(t, app)
	path := "/api/v1/professionals/" + id + "/commission"
	body := commissionBody("percentage", "rate_basis_points", 1250)

	for _, malformed := range []string{`{}`, `{"commission":null}`, `{"commission":{"type":"percentage","rate_basis_points":1.5}}`, `{"commission":{"type":"percentage","rate_basis_points":0,"amount_cents":null}}`} {
		response := app.request(t, http.MethodPut, path, json.RawMessage(malformed))
		assertStatus(t, response, http.StatusBadRequest)
		assertCommissionError(t, response, "validation_failed")
	}
	assertStatus(t, catalogRawRequest(t, app, http.MethodPut, path, body, trustedOrigin, false, true), http.StatusForbidden)
	assertStatus(t, catalogRawRequest(t, app, http.MethodPut, path, body, "https://other.example.test", true, true), http.StatusForbidden)
	assertStatus(t, catalogRawRequest(t, app, http.MethodPut, path, body, trustedOrigin, true, false), http.StatusUnauthorized)

	professional := independentClient(t, app)
	loginProfessional(t, professional)
	assertStatus(t, professional.request(t, http.MethodPut, path, body), http.StatusForbidden)
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/password/change", map[string]string{"new_password": "senha-definitiva"}), http.StatusNoContent)
	response := professional.request(t, http.MethodPut, path, body)
	assertStatus(t, response, http.StatusForbidden)
	assertCommissionError(t, response, "forbidden")

	otherOwner := independentClient(t, app)
	other := defaultOwnerRegistration()
	other.Email = "other@example.test"
	other.Slug = "other-salon"
	registerAndConfirmOwner(t, otherOwner, other)
	assertStatus(t, otherOwner.request(t, http.MethodPut, path, body), http.StatusNotFound)

	expireCatalogTrial(t)
	response = app.request(t, http.MethodPut, path, body)
	assertStatus(t, response, http.StatusForbidden)
	assertCommissionError(t, response, "read_only")
	assertDefaultCommission(t, app.request(t, http.MethodGet, path, nil), "percentage", 0, false)
}

func commissionBody(ruleType, unit string, value int64) map[string]any {
	return map[string]any{"commission": map[string]any{"type": ruleType, unit: value}}
}

func assertCommissionError(t *testing.T, response *http.Response, code string) {
	t.Helper()
	var failure struct{ Code string }
	decodeJSON(t, response, &failure)
	if failure.Code != code {
		t.Fatalf("error code = %q, want %q", failure.Code, code)
	}
}
