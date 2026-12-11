package finance

import (
	"context"
	"errors"
	"time"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/platform/pagination"

	"github.com/google/uuid"
)

var (
	errForbidden     = errors.New("financial records are outside the principal's scope")
	errInvalidLimit  = errors.New("invalid financial records page limit")
	errInvalidOffset = errors.New("invalid financial records page offset")
)

type RecordsQuery struct {
	StartDate      *time.Time
	EndDate        *time.Time
	ProfessionalID uuid.NullUUID
	Limit          int
	Offset         int
}

type Record struct {
	ID                    uuid.UUID
	AppointmentID         uuid.NullUUID // Invalid for a walk-in.
	ProfessionalID        uuid.UUID
	ProfessionalName      string
	ServiceID             uuid.UUID
	ServiceName           string
	ClientName            string // Empty when the client was not identified.
	OccurredAt            time.Time
	CompletedAt           time.Time
	ChargedAmountCents    int32
	PaymentMethod         string // Empty when the service was free.
	CommissionAmountCents int32
	VoidedAt              *time.Time // Nil while the record counts toward the indicators.
}

type RecordsPage struct {
	Period   Period
	TimeZone string
	Summary  Summary
	Records  []Record
	Offset   int
	HasMore  bool
}

// recordsScope is the validated filter the store applies inside the establishment.
type recordsScope struct {
	Tenant         uuid.UUID
	ProfessionalID uuid.NullUUID
	Period         *Period // Nil asks the store for the default period in the establishment's zone.
	Limit          int
	Offset         int
}

type store interface {
	readRecords(context.Context, recordsScope, func() time.Time) (RecordsPage, error)
}

type Service struct {
	store store
	now   func() time.Time
}

func NewService(store store, now func() time.Time) *Service {
	return &Service{store: store, now: now}
}

// ListRecords stays available in read-only mode: it only reads what was already recorded.
func (service *Service) ListRecords(ctx context.Context, principal auth.Principal, query RecordsQuery) (RecordsPage, error) {
	tenant, professional, err := resolveScope(principal, query.ProfessionalID)
	if err != nil {
		return RecordsPage{}, err
	}
	period, err := requestedPeriod(query.StartDate, query.EndDate)
	if err != nil {
		return RecordsPage{}, err
	}
	if query.Limit < pagination.MinLimit || query.Limit > pagination.MaxLimit {
		return RecordsPage{}, errInvalidLimit
	}
	if query.Offset < pagination.MinOffset || query.Offset > pagination.MaxOffset {
		return RecordsPage{}, errInvalidOffset
	}
	return service.store.readRecords(ctx, recordsScope{
		Tenant: tenant, ProfessionalID: professional, Period: period, Limit: query.Limit, Offset: query.Offset,
	}, service.now)
}

// resolveScope applies the staff scope shared with the Agenda. An owner filter outside the establishment
// matches nothing, as in the Agenda.
func resolveScope(principal auth.Principal, requestedProfessional uuid.NullUUID) (uuid.UUID, uuid.NullUUID, error) {
	tenant, professional, ok := auth.StaffScope(principal, requestedProfessional)
	if !ok {
		return uuid.Nil, uuid.NullUUID{}, errForbidden
	}
	return tenant, professional, nil
}
