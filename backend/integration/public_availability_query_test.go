//go:build integration

package integration_test

import (
	"context"
	"testing"
	"time"

	db "barbershop-app/backend/db/generated"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestPublicAvailabilityBoundsOccupancyReadsWithGenericPlan(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	tx, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Keep the migrated indexes and seed uneven histories without creating unrelated fixtures.
	if _, err := tx.Exec(ctx, `
		CREATE TEMP TABLE professional_schedule_blocks
		(LIKE public.professional_schedule_blocks INCLUDING ALL) ON COMMIT DROP;
		CREATE TEMP TABLE appointments
		(LIKE public.appointments INCLUDING ALL) ON COMMIT DROP;
		SET LOCAL plan_cache_mode = force_generic_plan;
	`); err != nil {
		t.Fatal(err)
	}
	establishment := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	professional := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	const historicalBlocks = 20000
	if _, err := tx.Exec(ctx, `
		INSERT INTO professional_schedule_blocks
		    (establishment_id, professional_id, starts_at, ends_at, created_by, operation_key)
		SELECT tenant_id, professional_id, starts_at, starts_at + interval '10 minutes', professional_id, gen_random_uuid()
		FROM (
		    SELECT $1::uuid AS tenant_id, $2::uuid AS professional_id, timestamptz '2020-01-01 UTC' + i * interval '1 hour' AS starts_at
		    FROM generate_series(1, $3::integer) AS i
		    UNION ALL
		    SELECT md5('tenant' || i / 100)::uuid, md5('professional' || i / 10)::uuid, timestamptz '2020-01-01 UTC' + i * interval '1 hour'
		    FROM generate_series(1, $3::integer) AS i
		) AS history
	`, establishment, professional, historicalBlocks); err != nil {
		t.Fatal(err)
	}
	const candidatesInDay = 96
	start := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	if _, err := tx.Exec(ctx, `
		INSERT INTO appointments (establishment_id, professional_id, service_id, client_id,
		    starts_at, ends_at, price_cents, duration_minutes, state)
		SELECT establishment_id, professional_id, professional_id, professional_id,
		    starts_at, ends_at, 1000, 10, 'scheduled'
		FROM professional_schedule_blocks
		UNION ALL
		SELECT $1::uuid, $2::uuid, $2::uuid, $2::uuid,
		    $3::timestamptz, $3::timestamptz + interval '15 minutes', 1000, 15, 'scheduled'
	`, establishment, professional, start); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "ANALYZE professional_schedule_blocks; ANALYZE appointments"); err != nil {
		t.Fatal(err)
	}
	readOccupancyRows := func(table string) int64 {
		t.Helper()
		var count int64
		err := tx.QueryRow(ctx, `
			SELECT seq_tup_read + idx_tup_fetch
			FROM pg_stat_xact_user_tables
			WHERE relid = $1::text::regclass
		`, table).Scan(&count)
		if err != nil {
			t.Fatal(err)
		}
		return count
	}
	before := map[string]int64{
		"professional_schedule_blocks": readOccupancyRows("professional_schedule_blocks"),
		"appointments":                 readOccupancyRows("appointments"),
	}
	ranges := make([]pgtype.Range[pgtype.Timestamptz], candidatesInDay)
	for index := range ranges {
		startsAt := start.Add(time.Duration(index) * 15 * time.Minute)
		ranges[index] = pgtype.Range[pgtype.Timestamptz]{
			Lower:     pgtype.Timestamptz{Time: startsAt, Valid: true},
			Upper:     pgtype.Timestamptz{Time: startsAt.Add(30 * time.Minute), Valid: true},
			LowerType: pgtype.Inclusive, UpperType: pgtype.Exclusive, Valid: true,
		}
	}
	free, err := db.New(tx).ListUnblockedPublicAvailabilityCandidates(ctx, db.ListUnblockedPublicAvailabilityCandidatesParams{
		CandidateRanges: ranges, EstablishmentID: establishment, ProfessionalID: professional,
	})
	if err != nil || len(free) != len(ranges)-1 || free[0] != 2 {
		t.Fatalf("expected only the first candidate to overlap the appointment, got %v, error = %v", free, err)
	}

	// Bound row reads without asserting a specific plan shape or elapsed time.
	for table, startingRows := range before {
		rowsRead := readOccupancyRows(table) - startingRows
		if rowsRead > candidatesInDay {
			t.Errorf("%s rows read = %d for %d candidates", table, rowsRead, candidatesInDay)
		}
	}
}
