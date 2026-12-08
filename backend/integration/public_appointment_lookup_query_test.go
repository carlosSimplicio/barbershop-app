//go:build integration

package integration_test

import (
	"strings"
	"testing"
	"time"

	db "barbershop-app/backend/db/generated"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestPublicAppointmentLookupSeeksByClientAndCursorWithGenericPlan(t *testing.T) {
	app := newTestApplication(t)
	pair := createAvailabilityPair(t, app, defaultOwnerRegistration(), 30, true)
	client := seedLookupClient(t, pair, lookupPhone)
	other := seedLookupClient(t, pair, otherLookupPhone)
	ctx := t.Context()
	tx, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL plan_cache_mode = force_generic_plan`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO appointments (establishment_id, client_id, service_id, professional_id,
			starts_at, ends_at, price_cents, duration_minutes, state)
		SELECT $1, CASE WHEN i % 2 = 0 THEN $2::uuid ELSE $3::uuid END, $4, $5,
			starts_at, starts_at + interval '30 minutes', 1000, 30,
			CASE WHEN i % 3 = 0 THEN 'canceled' ELSE 'scheduled' END
		FROM generate_series(-12000, 200) AS i
		CROSS JOIN LATERAL (SELECT $6::timestamptz + i * interval '1 hour' AS starts_at) AS slot`,
		pair.establishmentID, client, other, pair.serviceID, pair.professionalID, lookupNow); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "ANALYZE appointments; ANALYZE clients"); err != nil {
		t.Fatal(err)
	}
	params := db.ListPublicAppointmentLookupParams{
		EstablishmentID: pgtype.UUID{Bytes: uuid.MustParse(pair.establishmentID), Valid: true},
		NormalizedPhone: lookupPhone,
		ReferenceTime:   pgtype.Timestamptz{Time: lookupNow, Valid: true},
		CursorStart:     pgtype.Timestamptz{Time: lookupNow.Add(40 * time.Hour), Valid: true},
		CursorID:        pgtype.UUID{Bytes: uuid.Nil, Valid: true},
		PageSize:        21,
	}
	result, err := db.New(tx).ListPublicAppointmentLookup(ctx, params)
	if err != nil || len(result) != int(params.PageSize) {
		t.Fatalf("lookup returned %d rows, error %v", len(result), err)
	}

	var prepared string
	if err := tx.QueryRow(ctx, `SELECT name FROM pg_prepared_statements
		WHERE statement LIKE '-- name: ListPublicAppointmentLookup :many%'`).Scan(&prepared); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE, COSTS OFF, TIMING OFF, SUMMARY OFF) EXECUTE "+
		pgx.Identifier{prepared}.Sanitize()+"($1,$2,$3,$4,$5,$6)", pgx.QueryExecModeSimpleProtocol,
		params.EstablishmentID, params.NormalizedPhone, params.ReferenceTime, params.CursorStart, params.CursorID, params.PageSize)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	plan := strings.Join(lines, "\n")
	if !strings.Contains(plan, "Index Scan using appointments_scheduled_lookup_idx") ||
		!strings.Contains(plan, "ROW(starts_at, id) > ROW($4, $5)") {
		t.Fatalf("lookup did not seek through the partial index and cursor:\n%s", plan)
	}
}
