package finance

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestDashboardFilterAndPaginationValidation(t *testing.T) {
	for _, test := range []struct {
		query, field, code string
	}{
		{"professional_id=", "professional_id", "invalid_uuid"},
		{"service_id=bad", "service_id", "invalid_uuid"},
		{"service_id=" + uuid.NewString() + "&service_id=" + uuid.NewString(), "service_id", "invalid_uuid"},
		{"payment_method=pix&payment_method=cash", "payment_method", "invalid_payment_method"},
		{"payment_method=transfer", "payment_method", "invalid_payment_method"},
		{"expense_limit=101", "expense_limit", "invalid_limit"},
		{"offset=-1", "offset", "invalid_offset"},
	} {
		t.Run(test.query, func(t *testing.T) {
			var refusal *dashboardFieldError
			if _, err := readDashboardQuery(test.query); !errors.As(err, &refusal) || refusal.Field != test.field || refusal.Code != test.code {
				t.Fatalf("got %v, want %s for %s", err, test.code, test.field)
			}
		})
	}
	professional, service := uuid.New(), uuid.New()
	query, err := readDashboardQuery("professional_id=" + professional.String() + "&service_id=" + service.String() +
		"&payment_method=pix&start_date=2027-01-01&end_date=2027-01-31&offset=20&expense_limit=2")
	if err != nil || query.isOverview() || query.ProfessionalID.UUID != professional || query.ServiceID.UUID != service ||
		query.PaymentMethod != "pix" || query.Period == nil || query.Period.days() != 31 ||
		query.ServicePage.Offset != 20 || query.ExpensePage.Limit != 2 {
		t.Fatalf("query = %+v, error = %v", query, err)
	}
}
