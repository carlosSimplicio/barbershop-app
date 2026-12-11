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
