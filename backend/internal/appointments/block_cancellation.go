package appointments

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	db "barbershop-app/backend/db/generated"
	"barbershop-app/backend/internal/auth"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	ErrCancellationNotAllowed = errors.New("appointment cancellation is outside the principal's scope")
	ErrCancellationReason     = errors.New("invalid appointment cancellation reason")
)

type BlockCancellation struct {
	ProfessionalID uuid.UUID
	BlockID        uuid.UUID
	AppointmentIDs []uuid.UUID
	Reason         string
	ChangedAt      time.Time
}

func NormalizeCancellationReason(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || strings.ContainsRune(value, 0) || !utf8.ValidString(value) {
		return "", ErrCancellationReason
	}
	return value, nil
}

// CancelForBlock shares the caller's block transaction and only audits actual state transitions.
func CancelForBlock(ctx context.Context, queries *db.Queries, principal auth.Principal, input BlockCancellation) (int64, error) {
	tenant, actor, err := cancellationScope(principal, input.ProfessionalID)
	if err != nil {
		return 0, err
	}
	reason, err := NormalizeCancellationReason(input.Reason)
	if err != nil {
		return 0, err
	}
	ids := make([]pgtype.UUID, 0, len(input.AppointmentIDs))
	for _, id := range input.AppointmentIDs {
		ids = append(ids, dbUUID(id))
	}
	return queries.CancelAppointmentsForBlock(ctx, db.CancelAppointmentsForBlockParams{
		EstablishmentID: dbUUID(tenant), ProfessionalID: dbUUID(input.ProfessionalID),
		BlockID: dbUUID(input.BlockID), AppointmentIds: ids, ChangedBy: dbUUID(actor),
		ChangedAt: dbTime(input.ChangedAt), Reason: pgtype.Text{String: reason, Valid: true},
	})
}

func cancellationScope(principal auth.Principal, professionalID uuid.UUID) (uuid.UUID, uuid.UUID, error) {
	tenant, tenantErr := uuid.Parse(principal.EstablishmentID)
	actor, actorErr := uuid.Parse(principal.UserID)
	if tenantErr != nil || actorErr != nil || (principal.Role != "owner" && (principal.Role != "professional" || actor != professionalID)) {
		return uuid.Nil, uuid.Nil, ErrCancellationNotAllowed
	}
	return tenant, actor, nil
}
