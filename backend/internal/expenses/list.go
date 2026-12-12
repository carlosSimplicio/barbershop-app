package expenses

import (
	"context"
	"time"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/finance"
	"barbershop-app/backend/internal/platform/pagination"
)

type listInput struct {
	Status    string
	StartDate *time.Time
	EndDate   *time.Time
	Limit     int
	Offset    int
}

// listQuery is the validated filter the store applies inside the establishment.
type listQuery struct {
	Status string
	Period *finance.Period // Nil asks for the default period when the status is paid.
	Limit  int
	Offset int
}

type expensePage struct {
	Expenses []expense
	Today    time.Time
	TimeZone string
	Period   *finance.Period // Nil unless the status is paid.
	CanWrite bool
	HasMore  bool
}

// list stays available in read-only mode and reports whether the expenses can be changed.
func (service *Service) list(ctx context.Context, principal auth.Principal, input listInput) (expensePage, error) {
	tenant, err := ownerTenant(principal)
	if err != nil {
		return expensePage{}, err
	}
	query := listQuery{Status: input.Status, Limit: input.Limit, Offset: input.Offset}
	switch input.Status {
	case statusPaid:
		if query.Period, err = finance.RequestedPeriod(input.StartDate, input.EndDate); err != nil {
			return expensePage{}, err
		}
	case statusPlanned, statusCanceled:
		if input.StartDate != nil {
			return expensePage{}, unexpectedPeriod("start_date")
		}
		if input.EndDate != nil {
			return expensePage{}, unexpectedPeriod("end_date")
		}
	default:
		return expensePage{}, errInvalidListStatus
	}
	if query.Limit < pagination.MinLimit || query.Limit > pagination.MaxLimit {
		return expensePage{}, errInvalidLimit
	}
	if query.Offset < pagination.MinOffset || query.Offset > pagination.MaxOffset {
		return expensePage{}, errInvalidOffset
	}
	return service.store.readExpenses(ctx, tenant, query, service.now, service.access.RequireWriteWithStore)
}

func unexpectedPeriod(field string) error {
	return &fieldError{field, "unexpected_period", "Informe um período somente para despesas pagas."}
}
