package appointments

import (
	"context"
	"errors"
	"time"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/platform/pagination"
	"barbershop-app/backend/internal/platform/ratelimit"

	"github.com/google/uuid"
)

var (
	errAgendaForbidden      = errors.New("operational agenda is outside the principal's scope")
	errAgendaStalePrincipal = errors.New("operational agenda principal credentials are stale")
	errAgendaInvalidLimit   = errors.New("invalid operational agenda page limit")
	errAgendaInvalidOffset  = errors.New("invalid operational agenda page offset")
)

type AgendaQuery struct {
	Date           *time.Time
	ProfessionalID uuid.NullUUID
	AppointmentID  uuid.NullUUID
	Limit          int
	Offset         int
}

type agendaAppointment struct {
	ID               uuid.UUID
	ProfessionalID   uuid.UUID
	ServiceID        uuid.UUID
	ProfessionalName string
	ServiceName      string
	ClientName       string
	StartsAt         time.Time
	EndsAt           time.Time
	State            string
	Version          int64
	PriceCents       int32
	Completion       *agendaCompletion
}

type agendaCompletion struct {
	ChargedAmountCents    int32
	PaymentMethod         string // Empty when the service was free.
	CommissionAmountCents int32
	CompletedAt           time.Time
	VoidedAt              *time.Time // Nil while the record counts toward the totals.
}

type agendaPage struct {
	Date         time.Time
	TimeZone     string
	AsOf         time.Time
	Offset       int
	Appointments []agendaAppointment
	WalkIns      []walkIn // Shares one page and one order with Appointments.
	HasMore      bool
	CanWrite     bool
}

type agendaWriteCheck func(context.Context, string, entitlements.Store) error

type agendaStore interface {
	readAgenda(context.Context, uuid.UUID, AgendaQuery, func() time.Time, agendaWriteCheck) (agendaPage, error)
	readAgendaAlerts(context.Context, uuid.UUID, int, int, func() time.Time) (agendaAlertsPage, error)
	readAgendaHistory(context.Context, uuid.UUID, uuid.NullUUID, uuid.UUID, int, int) (agendaHistoryPage, error)
	readAgendaOptions(context.Context, uuid.UUID, uuid.NullUUID) (BookingOptions, error)
	readAgendaAvailability(context.Context, uuid.UUID, uuid.NullUUID, agendaAvailabilityQuery, func() time.Time) (ReschedulingAvailability, error)
	createAgendaAppointment(context.Context, agendaBookingScope, CreateInput, []byte, func() time.Time, agendaWriteCheck) (agendaBookingConfirmation, error)
	correctWalkIn(context.Context, agendaBookingScope, agendaCompletionCorrection, func() time.Time, agendaWriteCheck) (walkInConfirmation, error)
	voidWalkIn(context.Context, agendaBookingScope, agendaCompletionVoid, func() time.Time, agendaWriteCheck) (walkInConfirmation, error)
	readWalkInHistory(context.Context, uuid.UUID, uuid.NullUUID, uuid.UUID, int, int) (agendaHistoryPage, error)
	createWalkIn(context.Context, agendaBookingScope, walkInInput, []byte, func() time.Time, agendaWriteCheck) (walkInConfirmation, error)
	rescheduleAgendaAppointment(context.Context, agendaBookingScope, ReschedulingInput, []byte, func() time.Time, agendaWriteCheck) (agendaBookingConfirmation, error)
	changeAgendaState(context.Context, agendaBookingScope, agendaStateChange, func() time.Time, agendaWriteCheck) (agendaBookingConfirmation, error)
	voidAgendaCompletion(context.Context, agendaBookingScope, agendaCompletionVoid, func() time.Time, agendaWriteCheck) (agendaBookingConfirmation, error)
	correctAgendaCompletion(context.Context, agendaBookingScope, agendaCompletionCorrection, func() time.Time, agendaWriteCheck) (agendaBookingConfirmation, error)
}

type AgendaService struct {
	store  agendaStore
	access *entitlements.Service
	keys   ratelimit.KeyGenerator
	now    func() time.Time
}

func NewAgendaService(store agendaStore, access *entitlements.Service, keys ratelimit.KeyGenerator, now func() time.Time) *AgendaService {
	return &AgendaService{store: store, access: access, keys: keys, now: now}
}

func (service *AgendaService) list(ctx context.Context, principal auth.Principal, query AgendaQuery) (agendaPage, error) {
	tenant, professional, err := resolveAgendaScope(principal, query.ProfessionalID)
	if err != nil {
		return agendaPage{}, err
	}
	query.ProfessionalID = professional
	if err := validateAgendaPagination(query.Limit, query.Offset); err != nil {
		return agendaPage{}, err
	}
	return service.store.readAgenda(ctx, tenant, query, service.now, service.access.RequireWriteWithStore)
}

func validateAgendaPagination(limit, offset int) error {
	if limit < pagination.MinLimit || limit > pagination.MaxLimit {
		return errAgendaInvalidLimit
	}
	if offset < pagination.MinOffset || offset > pagination.MaxOffset {
		return errAgendaInvalidOffset
	}
	return nil
}

func (service *AgendaService) options(ctx context.Context, principal auth.Principal) (BookingOptions, error) {
	tenant, professional, err := resolveAgendaScope(principal, uuid.NullUUID{})
	if err != nil {
		return BookingOptions{}, err
	}
	return service.store.readAgendaOptions(ctx, tenant, professional)
}

func resolveAgendaScope(principal auth.Principal, requestedProfessional uuid.NullUUID) (uuid.UUID, uuid.NullUUID, error) {
	tenant, err := uuid.Parse(principal.EstablishmentID)
	if err != nil || principal.PasswordChangeRequired {
		return uuid.Nil, uuid.NullUUID{}, errAgendaForbidden
	}
	switch principal.Role {
	case "owner":
		return tenant, requestedProfessional, nil
	case "professional":
		professional, err := uuid.Parse(principal.UserID)
		if err != nil || requestedProfessional.Valid && requestedProfessional.UUID != professional {
			return uuid.Nil, uuid.NullUUID{}, errAgendaForbidden
		}
		return tenant, uuid.NullUUID{UUID: professional, Valid: true}, nil
	default:
		return uuid.Nil, uuid.NullUUID{}, errAgendaForbidden
	}
}
