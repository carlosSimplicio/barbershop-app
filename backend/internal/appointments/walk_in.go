package appointments

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/clients"

	"github.com/google/uuid"
)

const (
	walkInCreationDigestDomain = "walk-in-creation:request"
	// professionalWalkInPastDays counts the civil days before today in which a professional may still register.
	professionalWalkInPastDays = 1
)

var (
	errWalkInNotFound = errors.New("walk-in not found")
	errWalkInChanged  = errors.New("walk-in version changed")
	errWalkInFuture   = errors.New("walk-in cannot happen in the future")
	errWalkInTooOld   = errors.New("a professional can only register walk-ins of today or yesterday")
)

type walkInPriceChangedError struct {
	CurrentPriceCents int32
}

func (walkInPriceChangedError) Error() string { return "walk-in service price changed" }

type walkInInput struct {
	OperationKey       uuid.UUID
	ProfessionalID     uuid.UUID
	ServiceID          uuid.UUID
	OccurredAt         time.Time
	TimeZone           string
	ExpectedPriceCents int32
	ChargedAmountCents *int64 // Nil charges the service price.
	PaymentMethod      string // Empty when the service was free.
	Client             *clients.Identity
}

type walkIn struct {
	ID               uuid.UUID
	ProfessionalID   uuid.UUID
	ServiceID        uuid.UUID
	ProfessionalName string
	ServiceName      string
	ClientName       string // Empty when the client was not identified.
	OccurredAt       time.Time
	RegisteredAt     time.Time
	Version          int64
	PriceCents       int32
	Completion       agendaCompletion
}

type walkInConfirmation struct {
	WalkIn   walkIn
	TimeZone string
}

func (service *AgendaService) registerWalkIn(ctx context.Context, principal auth.Principal, input walkInInput) (walkInConfirmation, error) {
	if _, _, err := resolveAgendaScope(principal, uuid.NullUUID{UUID: input.ProfessionalID, Valid: true}); err != nil {
		return walkInConfirmation{}, err
	}
	if input.ChargedAmountCents != nil && principal.Role != "owner" {
		return walkInConfirmation{}, errAgendaForbidden
	}
	scope, err := agendaWriteScope(principal)
	if err != nil {
		return walkInConfirmation{}, err
	}
	if err := validateChargedAmount(input.ChargedAmountCents); err != nil {
		return walkInConfirmation{}, err
	}
	// The expected price is confirmed against the catalog before it is charged.
	if err := validateCompletionPayment(chargedAmount(input.ChargedAmountCents, input.ExpectedPriceCents), input.PaymentMethod); err != nil {
		return walkInConfirmation{}, err
	}
	// Stable encoding and a separate domain bind a replay to the original staff identity and request.
	var client []string
	if input.Client != nil {
		client = []string{input.Client.Name, input.Client.Phone}
	}
	request, err := json.Marshal([]any{scope.Tenant, principal.UserID, principal.Role, input.ProfessionalID, input.ServiceID,
		input.OccurredAt.UTC().Format(time.RFC3339Nano), input.TimeZone, input.ExpectedPriceCents, input.ChargedAmountCents,
		input.PaymentMethod, client})
	if err != nil {
		return walkInConfirmation{}, err
	}
	digest := service.keys.Key(walkInCreationDigestDomain, string(request))
	return service.store.createWalkIn(ctx, scope, input, digest, service.now, service.access.RequireWriteWithStore)
}

func validateWalkInOccurrence(occurredAt, at time.Time, location *time.Location, restrictProfessional bool) error {
	if occurredAt.After(at) {
		return errWalkInFuture
	}
	if restrictProfessional && civilDaysBetween(occurredAt, at, location) > professionalWalkInPastDays {
		return errWalkInTooOld
	}
	return nil
}

// civilDaysBetween counts calendar days in the establishment zone, so a short or long
// day around an offset change still counts as one.
func civilDaysBetween(earlier, later time.Time, location *time.Location) int {
	earlierYear, earlierMonth, earlierDay := earlier.In(location).Date()
	laterYear, laterMonth, laterDay := later.In(location).Date()
	start := time.Date(earlierYear, earlierMonth, earlierDay, 0, 0, 0, 0, time.UTC)
	end := time.Date(laterYear, laterMonth, laterDay, 0, 0, 0, 0, time.UTC)
	return int(end.Sub(start).Hours() / 24)
}
