package professionals

import "testing"

func TestCommissionRuleValidatesUnitsAndLimits(t *testing.T) {
	negative, zero, rate, maxRate, excessiveRate := int64(-1), int64(0), int64(1250), int64(10_000), int64(10_001)
	fixed, maxFixed, excessiveFixed := int64(2500), int64(9_007_199_254_740_991), int64(9_007_199_254_740_992)
	for _, test := range []struct {
		name  string
		rule  CommissionRule
		valid bool
	}{
		{"explicit zero percent", CommissionRule{Type: CommissionPercentage, RateBasisPoints: &zero}, true},
		{"fraction of a percent", CommissionRule{Type: CommissionPercentage, RateBasisPoints: &rate}, true},
		{"one hundred percent", CommissionRule{Type: CommissionPercentage, RateBasisPoints: &maxRate}, true},
		{"negative percentage", CommissionRule{Type: CommissionPercentage, RateBasisPoints: &negative}, false},
		{"excessive percentage", CommissionRule{Type: CommissionPercentage, RateBasisPoints: &excessiveRate}, false},
		{"percentage without rate", CommissionRule{Type: CommissionPercentage}, false},
		{"percentage with amount", CommissionRule{Type: CommissionPercentage, AmountCents: &zero}, false},
		{"percentage with both units", CommissionRule{Type: CommissionPercentage, RateBasisPoints: &rate, AmountCents: &zero}, false},
		{"explicit zero cents", CommissionRule{Type: CommissionFixed, AmountCents: &zero}, true},
		{"fixed amount", CommissionRule{Type: CommissionFixed, AmountCents: &fixed}, true},
		{"highest exact JSON amount", CommissionRule{Type: CommissionFixed, AmountCents: &maxFixed}, true},
		{"negative amount", CommissionRule{Type: CommissionFixed, AmountCents: &negative}, false},
		{"unsafe JSON amount", CommissionRule{Type: CommissionFixed, AmountCents: &excessiveFixed}, false},
		{"fixed without amount", CommissionRule{Type: CommissionFixed}, false},
		{"fixed with rate", CommissionRule{Type: CommissionFixed, RateBasisPoints: &zero}, false},
		{"fixed with both units", CommissionRule{Type: CommissionFixed, RateBasisPoints: &zero, AmountCents: &fixed}, false},
		{"unknown type", CommissionRule{Type: "other", AmountCents: &zero}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := test.rule.Valid(); got != test.valid {
				t.Fatalf("Valid() = %t, want %t", got, test.valid)
			}
		})
	}
}
