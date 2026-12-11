package appointments

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/professionals"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	errAgendaPaymentRequired   = errors.New("charged appointment requires a supported payment method")
	errAgendaInvalidAmount     = errors.New("charged amount is outside the supported range")
	errAgendaPaymentNotAllowed = errors.New("free appointment cannot have a payment method")
)

// MaxChargedAmountCents is independent of the catalog price limit, which governs offerings rather than receipts.
const MaxChargedAmountCents = 9_999_999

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

func validateChargedAmount(amount *int64) error {
	if amount != nil && (*amount < 0 || *amount > MaxChargedAmountCents) {
		return errAgendaInvalidAmount
	}
	return nil
}

// chargedAmount falls back to the registered price when the owner did not adjust the amount.
func chargedAmount(adjusted *int64, registeredPriceCents int32) int32 {
	if adjusted == nil {
		return registeredPriceCents
	}
	return int32(*adjusted)
}

func applicableCommission(specific, standard *professionals.CommissionRule) *professionals.CommissionRule {
	if specific != nil {
		return specific
	}
	return standard
}

// commissionInForce requires the professional's user lock, taken before the caller captures the recorded time.
// Both commission setters take that lock, so their rules cannot change during the transaction.
func commissionInForce(ctx context.Context, queries *db.Queries, tenant, professional, service pgtype.UUID) (*professionals.CommissionRule, error) {
	row, err := queries.GetCompletionCommissionRules(ctx, db.GetCompletionCommissionRulesParams{
		EstablishmentID: tenant, ProfessionalID: professional, ServiceID: service,
	})
	if err != nil {
		return nil, fmt.Errorf("read completion commission rules: %w", err)
	}
	rule := applicableCommission(
		professionals.CommissionRuleFromColumns(row.CommissionRateBasisPoints, row.CommissionAmountCents),
		professionals.CommissionRuleFromColumns(row.DefaultRateBasisPoints, row.DefaultAmountCents),
	)
	if rule == nil || !rule.Valid() {
		return nil, errors.New("stored commission rule is invalid")
	}
	return rule, nil
}

func recordAgendaCompletion(ctx context.Context, queries *db.Queries, tenant, actor pgtype.UUID, reservation db.GetAgendaReservationRow, charged int32, method string, at time.Time) error {
	rule, err := commissionInForce(ctx, queries, tenant, reservation.ProfessionalID, reservation.ServiceID)
	if err != nil {
		return err
	}
	rate, amount := professionals.CommissionColumns(rule)
	written, err := queries.InsertAppointmentServiceRecord(ctx, db.InsertAppointmentServiceRecordParams{
		EstablishmentID: tenant, AppointmentID: reservation.ID,
		ChargedAmountCents: charged, PaymentMethod: pgtype.Text{String: method, Valid: method != ""},
		CommissionRateBasisPoints: rate, CommissionRuleAmountCents: amount,
		CommissionAmountCents: rule.CommissionFor(charged),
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

// completionMatchesReceipt is false when the appointment has no current record.
func completionMatchesReceipt(ctx context.Context, queries *db.Queries, tenant, appointment pgtype.UUID, charged int32, method string) (bool, error) {
	recorded, err := queries.GetCurrentServiceRecord(ctx, db.GetCurrentServiceRecordParams{
		EstablishmentID: tenant, AppointmentID: appointment,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read recorded completion: %w", err)
	}
	return recorded.ChargedAmountCents == charged && recorded.PaymentMethod.String == method, nil
}
