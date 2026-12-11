package finance

import (
	"context"
	"errors"
	"testing"
	"time"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/platform/pagination"

	"github.com/google/uuid"
)

type recordingStore struct {
	scope *recordsScope
}

func (store *recordingStore) readRecords(_ context.Context, scope recordsScope, _ func() time.Time) (RecordsPage, error) {
	store.scope = &scope
	return RecordsPage{}, nil
}

func TestListRecordsReadsOnlyTheResolvedScope(t *testing.T) {
	tenant, professional, colleague := uuid.New(), uuid.New(), uuid.New()
	ownerPrincipal := auth.Principal{UserID: uuid.NewString(), EstablishmentID: tenant.String(), Role: "owner"}
	professionalPrincipal := auth.Principal{UserID: professional.String(), EstablishmentID: tenant.String(), Role: "professional"}
	only := func(id uuid.UUID) uuid.NullUUID { return uuid.NullUUID{UUID: id, Valid: true} }
	for _, test := range []struct {
		name      string
		principal auth.Principal
		requested uuid.NullUUID
		want      uuid.NullUUID
		err       error
	}{
		{"owner filters one professional", ownerPrincipal, only(colleague), only(colleague), nil},
		{"professional reads own records by default", professionalPrincipal, uuid.NullUUID{}, only(professional), nil},
		{"professional cannot read a colleague", professionalPrincipal, only(colleague), uuid.NullUUID{}, errForbidden},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := &recordingStore{}
			_, err := NewService(store, time.Now).ListRecords(context.Background(), test.principal, RecordsQuery{
				ProfessionalID: test.requested, Limit: pagination.DefaultLimit,
			})
			if !errors.Is(err, test.err) {
				t.Fatalf("error = %v, want %v", err, test.err)
			}
			if test.err != nil {
				if store.scope != nil {
					t.Fatal("store read despite the refusal")
				}
				return
			}
			if store.scope.Tenant != tenant || store.scope.ProfessionalID != test.want {
				t.Fatalf("scope = %+v, want tenant %s and professional %+v", store.scope, tenant, test.want)
			}
		})
	}
}

func TestListRecordsRejectsInvalidPagesAndPeriodsBeforeReading(t *testing.T) {
	principal := auth.Principal{UserID: uuid.NewString(), EstablishmentID: uuid.NewString(), Role: "owner"}
	start := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	before := start.AddDate(0, 0, -1)
	for _, test := range []struct {
		name  string
		query RecordsQuery
		err   error
	}{
		{"limit below the minimum", RecordsQuery{Limit: pagination.MinLimit - 1}, errInvalidLimit},
		{"limit above the maximum", RecordsQuery{Limit: pagination.MaxLimit + 1}, errInvalidLimit},
		{"negative offset", RecordsQuery{Limit: pagination.DefaultLimit, Offset: -1}, errInvalidOffset},
		{"inverted period", RecordsQuery{Limit: pagination.DefaultLimit, StartDate: &start, EndDate: &before}, errPeriodOrder},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := &recordingStore{}
			_, err := NewService(store, time.Now).ListRecords(context.Background(), principal, test.query)
			if !errors.Is(err, test.err) || store.scope != nil {
				t.Fatalf("error = %v, store read = %t; want %v without reading", err, store.scope != nil, test.err)
			}
		})
	}
}
