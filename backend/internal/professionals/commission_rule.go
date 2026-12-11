package professionals

type CommissionType string

const (
	CommissionPercentage CommissionType = "percentage"
	CommissionFixed      CommissionType = "fixed"

	MaxCommissionRateBasisPoints = 10_000
	MaxCommissionAmountCents     = 9_007_199_254_740_991
)

type CommissionRule struct {
	Type            CommissionType `json:"type"`
	RateBasisPoints *int64         `json:"rate_basis_points,omitempty"`
	AmountCents     *int64         `json:"amount_cents,omitempty"`
}

func (rule CommissionRule) Valid() bool {
	switch rule.Type {
	case CommissionPercentage:
		return rule.AmountCents == nil && rule.RateBasisPoints != nil &&
			*rule.RateBasisPoints >= 0 && *rule.RateBasisPoints <= MaxCommissionRateBasisPoints
	case CommissionFixed:
		return rule.RateBasisPoints == nil && rule.AmountCents != nil &&
			*rule.AmountCents >= 0 && *rule.AmountCents <= MaxCommissionAmountCents
	default:
		return false
	}
}

// CommissionFor returns the commission in cents that a valid rule produces for the amount actually charged.
func (rule CommissionRule) CommissionFor(chargedAmountCents int32) int32 {
	charged := int64(chargedAmountCents)
	if rule.Type == CommissionFixed {
		return int32(min(*rule.AmountCents, charged))
	}
	// Adding half of the divisor before the integer division rounds half a cent up.
	return int32((charged**rule.RateBasisPoints + MaxCommissionRateBasisPoints/2) / MaxCommissionRateBasisPoints)
}
