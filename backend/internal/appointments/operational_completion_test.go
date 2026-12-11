package appointments

import (
	"errors"
	"testing"

	"barbershop-app/backend/internal/professionals"
)

func TestCompletionPaymentFollowsTheChargedAmount(t *testing.T) {
	for _, test := range []struct {
		name    string
		charged int32
		method  string
		want    error
	}{
		{"pix", 1000, "pix", nil},
		{"card", 1000, "card", nil},
		{"cash", 1, "cash", nil},
		{"charged without method", 1000, "", errAgendaPaymentRequired},
		{"charged with unknown method", 1000, "check", errAgendaPaymentRequired},
		{"free without method", 0, "", nil},
		{"free with method", 0, "pix", errAgendaPaymentNotAllowed},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := validateCompletionPayment(test.charged, test.method); !errors.Is(err, test.want) {
				t.Fatalf("validateCompletionPayment(%d, %q) = %v, want %v", test.charged, test.method, err, test.want)
			}
		})
	}
}

func TestChargedAmountDefaultsToTheRegisteredPriceWithinLimits(t *testing.T) {
	amount := func(value int64) *int64 { return &value }
	for _, test := range []struct {
		adjusted *int64
		want     int32
		err      error
	}{
		{nil, 1000, nil},
		{amount(0), 0, nil},
		{amount(MaxChargedAmountCents), MaxChargedAmountCents, nil},
		{amount(-1), 0, errAgendaInvalidAmount},
		{amount(MaxChargedAmountCents + 1), 0, errAgendaInvalidAmount},
	} {
		err := validateChargedAmount(test.adjusted)
		if !errors.Is(err, test.err) {
			t.Fatalf("validateChargedAmount = %v, want %v", err, test.err)
		}
		if err == nil && chargedAmount(test.adjusted, 1000) != test.want {
			t.Fatalf("charged amount = %d, want %d", chargedAmount(test.adjusted, 1000), test.want)
		}
	}
}

func TestApplicableCommissionPrefersTheSpecificRule(t *testing.T) {
	zero, rate, amount := int64(0), int64(1250), int64(500)
	standard := &professionals.CommissionRule{Type: professionals.CommissionPercentage, RateBasisPoints: &rate}
	if got := applicableCommission(nil, standard); got != standard {
		t.Fatalf("inherited rule = %+v", got)
	}
	for _, specific := range []*professionals.CommissionRule{
		{Type: professionals.CommissionFixed, AmountCents: &amount},
		{Type: professionals.CommissionPercentage, RateBasisPoints: &zero},
	} {
		if got := applicableCommission(specific, standard); got != specific {
			t.Fatalf("specific rule = %+v, want %+v", got, specific)
		}
	}
}
