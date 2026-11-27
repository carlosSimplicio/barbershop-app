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

var ErrNotFound = errors.New("schedule resource not found")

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
	Items    []Block
	TimeZone string
	CanWrite bool
	HasMore  bool
}

type ListInput struct {
	View   View
	Limit  int
	Offset int
}

type Store interface {
	List(context.Context, string, uuid.UUID, ListInput, time.Time) (Page, error)
}

type WriteEntitlements interface {
	RequireWrite(context.Context, string) error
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
	// Match the timestamp precision used by PostgreSQL for the same boundary test.
	asOf := service.now().UTC().Truncate(time.Microsecond)
	query := input
	query.Limit++
	page, err := service.store.List(ctx, principal.EstablishmentID, professionalID, query, asOf)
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
	}
	for i := range page.Items {
		page.Items[i].Status = page.Items[i].statusAt(asOf)
	}
	return page, nil
}

func canAccess(principal auth.Principal, professionalID uuid.UUID) bool {
	return principal.Role == "owner" || (principal.Role == "professional" && principal.UserID == professionalID.String())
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
