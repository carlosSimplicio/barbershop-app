package professionals

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestDecodeCommissionRequestPreservesNullAndExplicitZero(t *testing.T) {
	for _, test := range []struct {
		body    string
		inherit bool
	}{
		{`{"commission":null}`, true},
		{`{"commission":{"type":"percentage","rate_basis_points":0}}`, false},
		{`{"commission":{"type":"fixed","amount_cents":0}}`, false},
	} {
		httpContext, _ := gin.CreateTestContext(httptest.NewRecorder())
		httpContext.Request = httptest.NewRequest(http.MethodPut, "/", strings.NewReader(test.body))
		rule, err := DecodeCommissionRequest(httpContext)
		if err != nil || (rule == nil) != test.inherit || (rule != nil && !rule.Valid()) {
			t.Fatalf("body %s returned rule=%+v err=%v", test.body, rule, err)
		}
	}
}

func TestDecodeCommissionRequestRejectsMissingOrInvalidFields(t *testing.T) {
	for _, test := range []struct{ name, body string }{
		{"missing value", `{}`},
		{"null body", `null`},
		{"wrong envelope key", `{"Commission":null}`},
		{"extra envelope key", `{"commission":null,"other":true}`},
		{"extra document", `{"commission":null} {}`},
		{"over limit", `{"commission":null}` + strings.Repeat(" ", 8192)},
		{"wrong rule key", `{"commission":{"Type":"fixed","amount_cents":0}}`},
		{"wrong unit key", `{"commission":{"type":"fixed","Amount_cents":0}}`},
		{"extra rule field", `{"commission":{"type":"fixed","amount_cents":0,"other":true}}`},
		{"incompatible null unit", `{"commission":{"type":"percentage","rate_basis_points":0,"amount_cents":null}}`},
		{"null unit", `{"commission":{"type":"fixed","amount_cents":null}}`},
		{"fraction", `{"commission":{"type":"percentage","rate_basis_points":1.5}}`},
		{"unsafe fixed integer", `{"commission":{"type":"fixed","amount_cents":9007199254740992}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			httpContext, _ := gin.CreateTestContext(httptest.NewRecorder())
			httpContext.Request = httptest.NewRequest(http.MethodPut, "/", strings.NewReader(test.body))
			rule, err := DecodeCommissionRequest(httpContext)
			if err == nil && (rule == nil || rule.Valid()) {
				t.Fatal("invalid request was accepted")
			}
		})
	}
}
