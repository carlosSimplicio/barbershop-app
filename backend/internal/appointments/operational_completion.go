package appointments

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/professionals"

	"github.com/jackc/pgx/v5/pgtype"
)

var (
	errAgendaPaymentRequired   = errors.New("charged appointment requires a supported payment method")
	errAgendaPaymentNotAllowed = errors.New("free appointment cannot have a payment method")
)

var paymentMethods = []string{"pix", "card", "cash"}

// validateCompletionPayment expects an empty method when none was informed.
func validateCompletionPayment(chargedAmountCents int32, method string) error {
	if chargedAmountCents == 0 {
		if method != "" {
			return errAgendaPaymentNotAllowed
		}
		return nil
	}
	if !slices.Contains(paymentMethods, method) {
		return errAgendaPaymentRequired
	}
	return nil
}

func applicableCommission(specific, standard *professionals.CommissionRule) *professionals.CommissionRule {
	if specific != nil {
		return specific
	}
	return standard
}

// The transaction holds the professional's user lock from before it captures at.
// Both commission setters take that lock, so their rules cannot change during the transition.
func recordAgendaCompletion(ctx context.Context, queries *db.Queries, tenant, actor pgtype.UUID, reservation db.GetAgendaReservationRow, method string, at time.Time) error {
	row, err := queries.GetCompletionCommissionRules(ctx, db.GetCompletionCommissionRulesParams{
		EstablishmentID: tenant, ProfessionalID: reservation.ProfessionalID, ServiceID: reservation.ServiceID,
	})
	if err != nil {
		return fmt.Errorf("read completion commission rules: %w", err)
	}
	rule := applicableCommission(
		professionals.CommissionRuleFromColumns(row.CommissionRateBasisPoints, row.CommissionAmountCents),
		professionals.CommissionRuleFromColumns(row.DefaultRateBasisPoints, row.DefaultAmountCents),
	)
	if rule == nil || !rule.Valid() {
		return errors.New("stored commission rule is invalid")
	}
	rate, amount := professionals.CommissionColumns(rule)
	written, err := queries.InsertAppointmentServiceRecord(ctx, db.InsertAppointmentServiceRecordParams{
		EstablishmentID: tenant, AppointmentID: reservation.ID,
		PaymentMethod:             pgtype.Text{String: method, Valid: method != ""},
		CommissionRateBasisPoints: rate, CommissionRuleAmountCents: amount,
		CommissionAmountCents: rule.CommissionFor(reservation.PriceCents),
		CompletedAt:           dbTime(at), CompletedBy: actor,
	})
	if err != nil {
		return fmt.Errorf("record appointment completion: %w", err)
	}
	if written != 1 {
		return fmt.Errorf("expected one service record, wrote %d", written)
	}
	return nil
}

func completionMatchesPayment(ctx context.Context, queries *db.Queries, tenant, appointment pgtype.UUID, method string) (bool, error) {
	recorded, err := queries.GetServiceRecordPaymentMethod(ctx, db.GetServiceRecordPaymentMethodParams{
		EstablishmentID: tenant, AppointmentID: appointment,
	})
	if err != nil {
		return false, fmt.Errorf("read recorded payment method: %w", err)
	}
	return recorded.String == method, nil
}
