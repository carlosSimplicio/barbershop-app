//go:build integration

package integration_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	db "barbershop-app/backend/db/generated"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type financialRecordSeed struct {
	id, professional    uuid.UUID
	completedAt         time.Time
	charged, commission int
	client              bool
	voided              bool
}

func seedFinancialRecord(t *testing.T, ctx context.Context, fixture appointmentSchemaFixture, seed financialRecordSeed) {
	t.Helper()
	client := uuid.NullUUID{UUID: fixture.client, Valid: seed.client}
	voidedAt := pgtype.Timestamptz{Time: seed.completedAt.Add(time.Hour), Valid: seed.voided}
	payment := pgtype.Text{String: "pix", Valid: seed.charged > 0}
	if _, err := integrationPool.Exec(ctx, `INSERT INTO service_records
		(id, establishment_id, professional_id, service_id, client_id, service_price_cents, charged_amount_cents, payment_method,
		 commission_rate_basis_points, commission_amount_cents, occurred_at, completed_at, completed_by, registered_at, walk_in_version,
		 voided_at, voided_by, void_reason)
		VALUES ($1, $2, $3, $4, $5, 1250, $6, $7, 1000, $8, $9, $9, $3, $9, 0,
		        $10, CASE WHEN $10::timestamptz IS NULL THEN NULL ELSE $3::uuid END,
		        CASE WHEN $10::timestamptz IS NULL THEN NULL ELSE 'Lançado por engano' END)`,
		seed.id, fixture.tenant, seed.professional, fixture.service, client, seed.charged, payment, seed.commission,
		seed.completedAt, voidedAt); err != nil {
		t.Fatal(err)
	}
}

func TestFinancialRecordQueriesFilterByCivilPeriodWithGenericPlans(t *testing.T) {
	resetDatabase(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	fixture := createAppointmentSchemaFixture(t, ctx, integrationPool)
	colleague := createAppointmentSchemaProfessional(t, ctx, integrationPool, fixture.tenant)
	foreign := createAppointmentSchemaFixture(t, ctx, integrationPool)
	id := func(suffix string) uuid.UUID { return uuid.MustParse("00000000-0000-4000-8000-0000000000" + suffix) }
	// São Paulo is three hours behind UTC in January 2027.
	localMidnight := time.Date(2027, time.January, 1, 3, 0, 0, 0, time.UTC)
	nextMonth := time.Date(2027, time.February, 1, 3, 0, 0, 0, time.UTC)
	tie := time.Date(2027, time.January, 15, 12, 0, 0, 0, time.UTC)
	for _, seed := range []financialRecordSeed{
		{id: id("01"), professional: fixture.professional, completedAt: localMidnight.Add(-time.Second), charged: 1000, commission: 100},
		{id: id("02"), professional: fixture.professional, completedAt: localMidnight, charged: 1000, commission: 100, client: true},
		{id: id("03"), professional: fixture.professional, completedAt: tie, charged: 0, commission: 0},
		{id: id("04"), professional: colleague, completedAt: tie, charged: 2000, commission: 300},
		{id: id("05"), professional: fixture.professional, completedAt: tie.Add(time.Hour), charged: 5000, commission: 500, voided: true},
		{id: id("06"), professional: fixture.professional, completedAt: nextMonth.Add(-time.Second), charged: 1500, commission: 150},
		{id: id("07"), professional: fixture.professional, completedAt: nextMonth, charged: 1000, commission: 100},
		// Clocks in São Paulo went back from 00:00 to 23:00 when daylight saving time ended on 2018-02-18.
		{id: id("08"), professional: fixture.professional, completedAt: time.Date(2018, time.February, 18, 1, 30, 0, 0, time.UTC), charged: 1000, commission: 100},
		{id: id("09"), professional: fixture.professional, completedAt: time.Date(2018, time.February, 18, 2, 30, 0, 0, time.UTC), charged: 1000, commission: 100},
		{id: id("10"), professional: fixture.professional, completedAt: time.Date(2018, time.February, 18, 3, 0, 0, 0, time.UTC), charged: 1000, commission: 100},
	} {
		seedFinancialRecord(t, ctx, fixture, seed)
	}
	seedFinancialRecord(t, ctx, foreign, financialRecordSeed{id: id("11"), professional: foreign.professional, completedAt: tie, charged: 9000, commission: 900})

	tx, err := integrationPool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Statements prepared by pgx can switch to generic plans, where the optional filter is not folded.
	if _, err := tx.Exec(ctx, "SET LOCAL plan_cache_mode = force_generic_plan"); err != nil {
		t.Fatal(err)
	}
	queries := db.New(tx)
	read := func(tenant uuid.UUID, professional uuid.NullUUID, start, end string) ([]uuid.UUID, db.SummarizeFinancialRecordsRow, []db.ListFinancialRecordsRow) {
		t.Helper()
		date := func(value string) pgtype.Date {
			parsed, err := time.Parse(time.DateOnly, value)
			if err != nil {
				t.Fatal(err)
			}
			return pgtype.Date{Time: parsed, Valid: true}
		}
		tenantID := pgtype.UUID{Bytes: tenant, Valid: true}
		professionalID := pgtype.UUID{Bytes: professional.UUID, Valid: professional.Valid}
		rows, err := queries.ListFinancialRecords(ctx, db.ListFinancialRecordsParams{
			EstablishmentID: tenantID, ProfessionalID: professionalID, StartDate: date(start), EndDate: date(end),
			TimeZone: "America/Sao_Paulo", PageLimit: 20, PageOffset: 0,
		})
		if err != nil {
			t.Fatal(err)
		}
		summary, err := queries.SummarizeFinancialRecords(ctx, db.SummarizeFinancialRecordsParams{
			EstablishmentID: tenantID, ProfessionalID: professionalID, StartDate: date(start), EndDate: date(end), TimeZone: "America/Sao_Paulo",
		})
		if err != nil {
			t.Fatal(err)
		}
		ids := make([]uuid.UUID, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.ID.Bytes)
		}
		return ids, summary, rows
	}
	everyone, own := uuid.NullUUID{}, uuid.NullUUID{UUID: fixture.professional, Valid: true}

	ids, summary, rows := read(fixture.tenant, everyone, "2027-01-01", "2027-01-31")
	// The list keeps the voided record, orders by recognition and breaks ties by the newest identifier.
	if want := []uuid.UUID{id("06"), id("05"), id("04"), id("03"), id("02")}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("establishment records = %v, want %v", ids, want)
	}
	if want := (db.SummarizeFinancialRecordsRow{CompletedCount: 4, RevenueCents: 4500, CommissionCents: 550}); summary != want {
		t.Fatalf("establishment summary = %+v, want %+v", summary, want)
	}
	if !rows[1].VoidedAt.Valid || rows[1].ChargedAmountCents != 5000 || rows[3].PaymentMethod.Valid ||
		rows[4].ClientName.String != "Cliente fictício" || rows[3].ClientName.Valid || rows[4].AppointmentID.Valid {
		t.Fatalf("unexpected record columns: %+v", rows)
	}

	ids, summary, _ = read(fixture.tenant, own, "2027-01-01", "2027-01-31")
	if want := []uuid.UUID{id("06"), id("05"), id("03"), id("02")}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("professional records = %v, want %v", ids, want)
	}
	if want := (db.SummarizeFinancialRecordsRow{CompletedCount: 3, RevenueCents: 2500, CommissionCents: 250}); summary != want {
		t.Fatalf("professional summary = %+v, want %+v", summary, want)
	}

	if ids, _, _ := read(fixture.tenant, own, "2026-12-31", "2026-12-31"); !reflect.DeepEqual(ids, []uuid.UUID{id("01")}) {
		t.Fatalf("previous civil day returned %v", ids)
	}
	if ids, _, _ := read(fixture.tenant, own, "2018-02-17", "2018-02-17"); !reflect.DeepEqual(ids, []uuid.UUID{id("09"), id("08")}) {
		t.Fatalf("repeated midnight returned %v", ids)
	}
	for name, professional := range map[string]uuid.NullUUID{
		"unknown establishment": everyone, "professional of another establishment": {UUID: foreign.professional, Valid: true},
	} {
		tenant := fixture.tenant
		if name == "unknown establishment" {
			tenant = uuid.New()
		}
		ids, summary, _ := read(tenant, professional, "2027-01-01", "2027-01-31")
		if len(ids) != 0 || summary != (db.SummarizeFinancialRecordsRow{}) {
			t.Fatalf("%s returned %v and %+v", name, ids, summary)
		}
	}
	if ids, summary, _ := read(foreign.tenant, everyone, "2027-01-01", "2027-01-31"); !reflect.DeepEqual(ids, []uuid.UUID{id("11")}) || summary.RevenueCents != 9000 {
		t.Fatalf("foreign establishment read %v and %+v", ids, summary)
	}
}
