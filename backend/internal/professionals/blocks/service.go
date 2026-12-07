package blocks

import (
	"context"
	"errors"
	"fmt"
	"time"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/entitlements"
	"barbershop-app/backend/internal/platform/pagination"

	"github.com/google/uuid"
)

var (
	ErrNotFound        = errors.New("schedule resource not found")
	ErrStalePrincipal  = errors.New("professional authentication is no longer current")
	ErrTimeZoneChanged = errors.New("schedule block time zone changed")
)

type fieldError struct {
	Field   string
	Code    string
	Message string
}

func (failure *fieldError) Error() string { return failure.Code }

type Status string

const (
	Upcoming  Status = "upcoming"
	Ongoing   Status = "ongoing"
	Ended     Status = "ended"
	Cancelled Status = "cancelled"
)

type View string

const (
	UpcomingView View = "upcoming"
	HistoryView  View = "history"
)

type Block struct {
	ID          uuid.UUID
	StartsAt    time.Time
	EndsAt      time.Time
	Reason      *string
	CancelledAt *time.Time
	Status      Status
}

type Page struct {
	Items      []Block
	TimeZone   string
	CanWrite   bool
	HasMore    bool
	NextCursor *string
}

type ListInput struct {
	View   View
	Limit  int
	Offset int
	Cursor *string
}

type CreateInput struct {
	TimeZone     string
	OperationKey uuid.UUID
	StartsAt     string
	EndsAt       string
	Reason       string
	Impact       *ImpactConfirmation
}

type validateWrite func(context.Context, entitlements.Store) error
type prepareBlock func(string) (Block, time.Time, error)

type Store interface {
	List(context.Context, string, uuid.UUID, ListInput, time.Time, *pageCursor) (Page, error)
	CheckTarget(context.Context, string, uuid.UUID) error
	Create(context.Context, auth.Principal, uuid.UUID, CreateInput, prepareBlock, validateWrite) (Block, error)
	Edit(context.Context, auth.Principal, uuid.UUID, uuid.UUID, EditInput, editBlock, validateWrite) (Block, error)
	Cancel(context.Context, auth.Principal, uuid.UUID, uuid.UUID, cancelBlock, validateWrite) (Block, error)
}

type WriteEntitlements interface {
	RequireWrite(context.Context, string) error
	RequireWriteWithStore(context.Context, string, entitlements.Store) error
}

type Service struct {
	store  Store
	writes WriteEntitlements
	now    func() time.Time
}

func NewService(store Store, writes WriteEntitlements) *Service {
	return &Service{store: store, writes: writes, now: time.Now}
}

func (service *Service) List(ctx context.Context, principal auth.Principal, professionalID uuid.UUID, input ListInput) (Page, error) {
	if !canAccess(principal, professionalID) {
		return Page{}, ErrNotFound
	}
	switch {
	case input.View != UpcomingView && input.View != HistoryView:
		return Page{}, &fieldError{Field: "view", Code: "invalid_view", Message: "Selecione vigentes e futuros ou histórico."}
	case input.Limit < pagination.MinLimit || input.Limit > pagination.MaxLimit:
		return Page{}, &fieldError{Field: "limit", Code: "invalid_limit", Message: fmt.Sprintf("Informe um limite entre %d e %d.", pagination.MinLimit, pagination.MaxLimit)}
	case input.Offset < pagination.MinOffset || input.Offset > pagination.MaxOffset:
		return Page{}, &fieldError{Field: "offset", Code: "invalid_offset", Message: "Informe um deslocamento válido."}
	}
	var after *pageCursor
	if input.Cursor != nil {
		var err error
		after, err = parseCursor(*input.Cursor, input.View)
		if err != nil {
			return Page{}, err
		}
	}
	// Match the timestamp precision used by PostgreSQL for the same boundary test.
	asOf := service.now().UTC().Truncate(time.Microsecond)
	query := input
	query.Limit++
	page, err := service.store.List(ctx, principal.EstablishmentID, professionalID, query, asOf, after)
	if err != nil {
		return Page{}, err
	}
	writeErr := service.writes.RequireWrite(ctx, principal.EstablishmentID)
	if writeErr != nil && !errors.Is(writeErr, entitlements.ErrReadOnly) {
		return Page{}, writeErr
	}
	page.CanWrite = writeErr == nil
	page.HasMore = len(page.Items) > input.Limit
	if page.HasMore {
		page.Items = page.Items[:input.Limit]
		cursor := nextCursor(input.View, page.Items[len(page.Items)-1])
		page.NextCursor = &cursor
	}
	for i := range page.Items {
		page.Items[i].Status = page.Items[i].statusAt(asOf)
	}
	return page, nil
}

func canAccess(principal auth.Principal, professionalID uuid.UUID) bool {
	return principal.Role == "owner" || (principal.Role == "professional" && principal.UserID == professionalID.String())
}

func (service *Service) Create(ctx context.Context, principal auth.Principal, professionalID uuid.UUID, input CreateInput) (Block, error) {
	if err := service.authorizeWrite(ctx, principal, professionalID); err != nil {
		return Block{}, err
	}
	if input.OperationKey == uuid.Nil {
		return Block{}, &fieldError{Field: "operation_key", Code: "invalid_operation_key", Message: "Informe uma chave de operação válida."}
	}
	if err := validateImpactConfirmation(input.Impact, false); err != nil {
		return Block{}, err
	}
	prepare := func(zone string) (Block, time.Time, error) {
		location, err := time.LoadLocation(zone)
		if err != nil {
			return Block{}, time.Time{}, err
		}
		now := service.now().UTC().Truncate(time.Microsecond)
		startsAt, endsAt, err := validateNewInterval(input.StartsAt, input.EndsAt, location, now)
		if err != nil {
			return Block{}, time.Time{}, err
		}
		reason, err := normalizeReason(input.Reason)
		return Block{StartsAt: startsAt, EndsAt: endsAt, Reason: reason}, now, err
	}
	block, err := service.store.Create(ctx, principal, professionalID, input, prepare, service.writeCheck(principal.EstablishmentID))
	if err != nil {
		return Block{}, err
	}
	block.Status = block.statusAt(service.now())
	return block, nil
}

func (service *Service) authorizeWrite(ctx context.Context, principal auth.Principal, professionalID uuid.UUID) error {
	if !canAccess(principal, professionalID) {
		return ErrNotFound
	}
	if err := service.store.CheckTarget(ctx, principal.EstablishmentID, professionalID); err != nil {
		return err
	}
	return service.writes.RequireWrite(ctx, principal.EstablishmentID)
}

func (service *Service) writeCheck(establishmentID string) validateWrite {
	return func(ctx context.Context, store entitlements.Store) error {
		return service.writes.RequireWriteWithStore(ctx, establishmentID, store)
	}
}

func (block Block) statusAt(now time.Time) Status {
	switch {
	case block.CancelledAt != nil:
		return Cancelled
	case !now.Before(block.EndsAt):
		return Ended
	case now.Before(block.StartsAt):
		return Upcoming
	default:
		return Ongoing
	}
}
