package finance

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/platform/pagination"
	api "barbershop-app/backend/openapi/generated"

	"github.com/google/uuid"
)

type dashboardPagination struct {
	Limit  int
	Offset int
}

type dashboardQuery struct {
	Period         *Period
	ProfessionalID uuid.NullUUID
	ServiceID      uuid.NullUUID
	PaymentMethod  string
	ServicePage    dashboardPagination
	ExpensePage    dashboardPagination
}

func (query dashboardQuery) isOverview() bool {
	return !query.ProfessionalID.Valid && !query.ServiceID.Valid && query.PaymentMethod == ""
}

type dashboardRecord struct {
	ID                    uuid.UUID
	ProfessionalID        uuid.UUID
	ProfessionalName      string
	ServiceID             uuid.UUID
	ServiceName           string
	RecognizedAt          time.Time
	ChargedAmountCents    int32
	CommissionAmountCents int32
	PaymentMethod         string
}

type dashboardExpense struct {
	ID           uuid.UUID
	Description  string
	CategoryName string
	PaidDate     time.Time
	AmountCents  int32
}

type dashboardExpenses struct {
	Items          []dashboardExpense
	TotalCents     int64
	NetIncomeCents int64
	HasMore        bool
}

type dashboardResult struct {
	Period          Period
	TimeZone        string
	Summary         Summary
	Services        []dashboardRecord
	HasMoreServices bool
	Expenses        *dashboardExpenses
}

type dashboardStore interface {
	readDashboard(context.Context, uuid.UUID, dashboardQuery, func() time.Time) (dashboardResult, error)
}

type DashboardService struct {
	store dashboardStore
	now   func() time.Time
}

func NewDashboardService(store dashboardStore, now func() time.Time) *DashboardService {
	return &DashboardService{store: store, now: now}
}

func (service *DashboardService) read(ctx context.Context, principal auth.Principal, rawQuery string) (dashboardQuery, dashboardResult, error) {
	tenant, _, ok := auth.StaffScope(principal, uuid.NullUUID{})
	if !ok || principal.Role != "owner" {
		return dashboardQuery{}, dashboardResult{}, errForbidden
	}
	query, err := readDashboardQuery(rawQuery)
	if err != nil {
		return dashboardQuery{}, dashboardResult{}, err
	}
	result, err := service.store.readDashboard(ctx, tenant, query, service.now)
	return query, result, err
}

type dashboardFieldError struct {
	Field   string
	Code    string
	Message string
}

func (refusal *dashboardFieldError) Error() string {
	return "invalid dashboard field " + refusal.Field + ": " + refusal.Code
}

func readDashboardQuery(rawQuery string) (dashboardQuery, error) {
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return dashboardQuery{}, &dashboardFieldError{Field: "query", Code: "invalid_query", Message: "Verifique os parâmetros informados."}
	}
	start, err := ReadPeriodDate(values, "start_date")
	if err != nil {
		return dashboardQuery{}, err
	}
	end, err := ReadPeriodDate(values, "end_date")
	if err != nil {
		return dashboardQuery{}, err
	}
	period, err := RequestedPeriod(start, end)
	if err != nil {
		return dashboardQuery{}, err
	}
	professional, err := readDashboardUUID(values, "professional_id")
	if err != nil {
		return dashboardQuery{}, err
	}
	serviceID, err := readDashboardUUID(values, "service_id")
	if err != nil {
		return dashboardQuery{}, err
	}
	payment, err := readDashboardPayment(values)
	if err != nil {
		return dashboardQuery{}, err
	}
	services, err := readDashboardPage(values, "limit", "offset")
	if err != nil {
		return dashboardQuery{}, err
	}
	expenses, err := readDashboardPage(values, "expense_limit", "expense_offset")
	if err != nil {
		return dashboardQuery{}, err
	}
	return dashboardQuery{
		Period: period, ProfessionalID: professional, ServiceID: serviceID, PaymentMethod: payment,
		ServicePage: services, ExpensePage: expenses,
	}, nil
}

func readDashboardUUID(values url.Values, field string) (uuid.NullUUID, error) {
	options, present := values[field]
	if !present {
		return uuid.NullUUID{}, nil
	}
	if len(options) == 1 && len(options[0]) == len(uuid.Nil.String()) {
		id, err := uuid.Parse(options[0])
		if err == nil {
			return uuid.NullUUID{UUID: id, Valid: true}, nil
		}
	}
	return uuid.NullUUID{}, &dashboardFieldError{Field: field, Code: "invalid_uuid", Message: "Informe um único identificador válido."}
}

func readDashboardPayment(values url.Values) (string, error) {
	const field = "payment_method"
	options, present := values[field]
	if !present {
		return "", nil
	}
	if len(options) == 1 && api.OperationalAgendaPaymentMethod(options[0]).Valid() {
		return options[0], nil
	}
	return "", &dashboardFieldError{Field: field, Code: "invalid_payment_method", Message: "Selecione uma única forma de pagamento disponível."}
}

func readDashboardPage(values url.Values, limitField, offsetField string) (dashboardPagination, error) {
	limit, ok := dashboardPageNumber(values, limitField, pagination.DefaultLimit, pagination.MinLimit, pagination.MaxLimit)
	if !ok {
		return dashboardPagination{}, &dashboardFieldError{Field: limitField, Code: "invalid_limit",
			Message: fmt.Sprintf("Informe um limite entre %d e %d.", pagination.MinLimit, pagination.MaxLimit)}
	}
	offset, ok := dashboardPageNumber(values, offsetField, pagination.DefaultOffset, pagination.MinOffset, pagination.MaxOffset)
	if !ok {
		return dashboardPagination{}, &dashboardFieldError{Field: offsetField, Code: "invalid_offset", Message: "Informe um deslocamento válido."}
	}
	return dashboardPagination{Limit: limit, Offset: offset}, nil
}

func dashboardPageNumber(values url.Values, field string, fallback, minimum, maximum int) (int, bool) {
	options, present := values[field]
	if !present {
		return fallback, true
	}
	if len(options) != 1 {
		return 0, false
	}
	value, err := strconv.Atoi(options[0])
	return value, err == nil && value >= minimum && value <= maximum
}
