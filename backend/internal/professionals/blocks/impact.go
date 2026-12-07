package blocks

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/appointments"
	"barbershop-app/backend/internal/auth"

	"github.com/google/uuid"
)

const (
	keepAll               = "keep_all"
	cancelAll             = "cancel_all"
	impactReferenceDomain = "schedule-block:appointment-impact"
)

type impactKeys interface {
	Key(domain, value string) []byte
}

type ImpactConfirmation struct {
	Reference     string
	Decision      string
	Justification string
}

type impactConflict struct {
	count     int
	reference string
}

func (*impactConflict) Error() string { return "appointment impact requires confirmation" }

type impactOperation struct {
	kind    string
	id      uuid.UUID
	version string
}

func readImpactConfirmation(raw json.RawMessage) (*ImpactConfirmation, error) {
	if raw == nil {
		return nil, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, errInvalidRequest
	}
	for field := range fields {
		switch field {
		case "reference", "decision", "justification":
		default:
			return nil, errInvalidRequest
		}
	}
	var confirmation ImpactConfirmation
	if err := readNonEmptyText(fields["reference"], "impact_confirmation.reference", &confirmation.Reference); err != nil {
		return nil, err
	}
	if err := readNonEmptyText(fields["decision"], "impact_confirmation.decision", &confirmation.Decision); err != nil {
		return nil, err
	}
	if justification, provided := fields["justification"]; provided {
		if err := readNonEmptyText(justification, "impact_confirmation.justification", &confirmation.Justification); err != nil {
			return nil, err
		}
	}
	return &confirmation, nil
}

func validateImpactConfirmation(confirmation *ImpactConfirmation) error {
	if confirmation == nil {
		return nil
	}
	if decoded, err := hex.DecodeString(confirmation.Reference); err != nil || len(decoded) != sha256.Size {
		return &fieldError{Field: "impact_confirmation.reference", Code: "invalid_value", Message: "Atualize a confirmação do impacto."}
	}
	switch confirmation.Decision {
	case keepAll:
		if confirmation.Justification == "" {
			return nil
		}
	case cancelAll:
		if _, err := appointments.NormalizeCancellationReason(confirmation.Justification); err != nil {
			return &fieldError{Field: "impact_confirmation.justification", Code: "invalid_reason", Message: "Informe uma justificativa para cancelar os agendamentos."}
		}
		return nil
	default:
		return &fieldError{Field: "impact_confirmation.decision", Code: "invalid_value", Message: "Escolha manter todas ou cancelar todas."}
	}
	return &fieldError{Field: "impact_confirmation.justification", Code: "invalid_value", Message: "A justificativa é usada ao cancelar agendamentos."}
}

func (store *PostgresStore) checkImpact(ctx context.Context, queries *db.Queries, target blockTarget, op impactOperation, proposed Block, confirmation *ImpactConfirmation) ([]uuid.UUID, error) {
	rows, err := queries.ListScheduledAppointmentImpact(ctx, db.ListScheduledAppointmentImpactParams{
		EstablishmentID: target.tenant, ProfessionalID: target.professional, StartsAt: dbTime(proposed.StartsAt), EndsAt: dbTime(proposed.EndsAt),
	})
	if err != nil {
		return nil, err
	}
	// With nothing left to keep or cancel there is no decision to confirm, even
	// when a confirmation was prepared for appointments that changed meanwhile.
	if len(rows) == 0 {
		return nil, nil
	}
	affected := make([]uuid.UUID, 0, len(rows))
	for _, id := range rows {
		affected = append(affected, id.Bytes)
	}
	// Include the sorted IDs so a different set with the same count requires a new decision.
	payload, err := json.Marshal([]any{target.tenant.Bytes, target.professional.Bytes, target.actor.Bytes, op.kind, op.id, op.version, proposed.StartsAt.UTC(), proposed.EndsAt.UTC(), proposed.Reason, affected})
	if err != nil {
		return nil, err
	}
	reference := hex.EncodeToString(store.impactKeys.Key(impactReferenceDomain, string(payload)))
	if confirmation == nil || subtle.ConstantTimeCompare([]byte(reference), []byte(confirmation.Reference)) != 1 {
		return nil, &impactConflict{count: len(affected), reference: reference}
	}
	return affected, nil
}

func cancelImpact(ctx context.Context, queries *db.Queries, principal auth.Principal, professionalID, blockID uuid.UUID, affected []uuid.UUID, at time.Time, confirmation *ImpactConfirmation) error {
	if confirmation == nil || confirmation.Decision != cancelAll || len(affected) == 0 {
		return nil
	}
	count, err := appointments.CancelForBlock(ctx, queries, principal, appointments.BlockCancellation{
		ProfessionalID: professionalID, BlockID: blockID, AppointmentIDs: affected, Reason: confirmation.Justification, ChangedAt: at,
	})
	if err == nil && count != int64(len(affected)) {
		return errors.New("affected appointment state changed during the block transaction")
	}
	return err
}
