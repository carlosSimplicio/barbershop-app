package finance

// Summary holds the indicators of a period, computed only from records that were not voided.
type Summary struct {
	CompletedCount     int64
	RevenueCents       int64
	CommissionCents    int64
	AverageTicketCents int64
}

func newSummary(completedCount, revenueCents, commissionCents int64) Summary {
	return Summary{
		CompletedCount: completedCount, RevenueCents: revenueCents, CommissionCents: commissionCents,
		AverageTicketCents: averageTicketCents(revenueCents, completedCount),
	}
}

// averageTicketCents rounds half up, like commissions, and is zero when nothing was completed.
func averageTicketCents(revenueCents, completedCount int64) int64 {
	if completedCount <= 0 {
		return 0
	}
	return (2*revenueCents + completedCount) / (2 * completedCount)
}
