package professionals

import (
	"math"
	"testing"
)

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

func TestCommissionForChargedAmount(t *testing.T) {
	percentage := func(rate int64) CommissionRule {
		return CommissionRule{Type: CommissionPercentage, RateBasisPoints: &rate}
	}
	fixed := func(amount int64) CommissionRule {
		return CommissionRule{Type: CommissionFixed, AmountCents: &amount}
	}
	for _, test := range []struct {
		name    string
		rule    CommissionRule
		charged int32
		want    int32
	}{
		{"below half a cent rounds down", percentage(4_999), 1, 0},
		{"exactly half a cent rounds up", percentage(5_000), 1, 1},
		{"above half a cent rounds up", percentage(5_001), 1, 1},
		{"half cent above a whole amount rounds up", percentage(1_250), 1_020, 128},
		{"exact percentage", percentage(1_250), 4_000, 500},
		{"zero percent", percentage(0), 4_000, 0},
		{"one hundred percent", percentage(MaxCommissionRateBasisPoints), 4_000, 4_000},
		{"percentage of a free service", percentage(MaxCommissionRateBasisPoints), 0, 0},
		{"fixed below the charged amount", fixed(2_500), 4_000, 2_500},
		{"fixed equal to the charged amount", fixed(4_000), 4_000, 4_000},
		{"fixed above the charged amount", fixed(4_001), 4_000, 4_000},
		{"zero fixed amount", fixed(0), 4_000, 0},
		{"fixed amount on a free service", fixed(2_500), 0, 0},
		{"largest percentage and amount", percentage(MaxCommissionRateBasisPoints), math.MaxInt32, math.MaxInt32},
		{"largest fixed amount", fixed(MaxCommissionAmountCents), math.MaxInt32, math.MaxInt32},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := test.rule.CommissionFor(test.charged); got != test.want {
				t.Fatalf("CommissionFor(%d) = %d, want %d", test.charged, got, test.want)
			}
		})
	}
}
