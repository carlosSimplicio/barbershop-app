//go:build integration

package integration_test

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func TestScheduleBlocksMigrationPreservesHistory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	schema := "schedule_blocks_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := integrationPool.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := integrationPool.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	config := integrationPool.Config()
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	database := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = database.Close() })

	_, currentFile, _, _ := runtime.Caller(0)
	directory := filepath.Join(filepath.Dir(currentFile), "..", "db", "migrations")
	const previousVersion, blocksVersion, upcomingIndexVersion, historyIndexesVersion, ongoingIndexVersion = 11, 12, 13, 14, 15
	if err := goose.UpToContext(ctx, database, directory, previousVersion); err != nil {
		t.Fatal(err)
	}

	insert := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	assertConstraint := func(constraint, query string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, query, args...)
		var postgresError *pgconn.PgError
		if !errors.As(err, &postgresError) || postgresError.ConstraintName != constraint {
			t.Fatalf("got error %v, want constraint %s", err, constraint)
		}
	}
	newProfessional := func() (uuid.UUID, uuid.UUID) {
		t.Helper()
		tenant, professional := uuid.New(), uuid.New()
		insert(`INSERT INTO establishments (id, name, slug, time_zone) VALUES ($1, 'Salão fictício', $2, 'America/Sao_Paulo')`, tenant, tenant.String())
		insert(`INSERT INTO users (id, establishment_id, email, normalized_email, role) VALUES ($1, $2, $3, $3, 'professional')`, professional, tenant, professional.String()+"@example.test")
		insert(`INSERT INTO professionals (user_id, establishment_id, name) VALUES ($1, $2, 'Profissional fictício')`, professional, tenant)
		return tenant, professional
	}
	tenant, professional := newProfessional()
	otherTenant, outsider := newProfessional()
	insert(`INSERT INTO professional_work_periods (establishment_id, professional_id, weekday, start_minute, end_minute)
		VALUES ($1, $2, 1, 480, 720)`, tenant, professional)

	applyBlocks := func() {
		t.Helper()
		if err := goose.UpToContext(ctx, database, directory, blocksVersion); err != nil {
			t.Fatalf("apply schedule blocks migration: %v", err)
		}
		var installedVersion int64
		if err := pool.QueryRow(ctx, `SELECT max(version_id) FROM goose_db_version WHERE is_applied`).Scan(&installedVersion); err != nil || installedVersion != blocksVersion {
			t.Fatalf("installed version = %d, err = %v, want %d", installedVersion, err, blocksVersion)
		}
	}
	applyBlocks()
	if err := goose.DownToContext(ctx, database, directory, previousVersion); err != nil {
		t.Fatalf("rollback with empty tables: %v", err)
	}
	var blocksTableMissing, revisionsTableMissing bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('professional_schedule_blocks') IS NULL,
		to_regclass('professional_schedule_block_revisions') IS NULL`).Scan(&blocksTableMissing, &revisionsTableMissing); err != nil || !blocksTableMissing || !revisionsTableMissing {
		t.Fatalf("empty rollback left either table installed: %v", err)
	}
	applyBlocks()

	var startMinute, endMinute int
	if err := pool.QueryRow(ctx, `SELECT w.start_minute, w.end_minute FROM professional_work_periods w
		JOIN professionals p ON (p.user_id, p.establishment_id) = (w.professional_id, w.establishment_id)
		WHERE w.establishment_id = $1 AND w.professional_id = $2 AND w.weekday = 1`, tenant, professional).Scan(&startMinute, &endMinute); err != nil || startMinute != 480 || endMinute != 720 {
		t.Fatalf("existing schedule = %d–%d, err = %v", startMinute, endMinute, err)
	}

	const insertBlock = `INSERT INTO professional_schedule_blocks
		(id, establishment_id, professional_id, starts_at, ends_at, created_by, operation_key)
		VALUES ($1, $2, $3, '2030-01-01 08:00-03', '2030-01-01 12:00-03', $4, $5)`
	block, otherBlock := uuid.New(), uuid.New()
	assertConstraint("professional_schedule_blocks_professional_fk", insertBlock, block, tenant, outsider, professional, uuid.New())
	assertConstraint("professional_schedule_blocks_created_by_fk", insertBlock, block, tenant, professional, outsider, uuid.New())
	insert(insertBlock, block, tenant, professional, professional, uuid.New())
	insert(insertBlock, otherBlock, otherTenant, outsider, outsider, uuid.New())
	assertConstraint("professional_schedule_blocks_cancelled_by_fk", `UPDATE professional_schedule_blocks
		SET cancelled_at = now(), cancelled_by = $2 WHERE id = $1`, block, outsider)

	if err := goose.DownToContext(ctx, database, directory, previousVersion); err == nil || !strings.Contains(err.Error(), "cannot roll back professional schedule blocks") {
		t.Fatalf("rollback with blocks but no revisions: %v", err)
	}

	const insertRevision = `INSERT INTO professional_schedule_block_revisions
		(establishment_id, block_id, changed_by, previous_starts_at, previous_ends_at, starts_at, ends_at, reason)
		VALUES ($1, $2, $3, '2030-01-01 08:00-03', '2030-01-01 12:00-03',
		'2030-01-01 08:00-03', '2030-01-01 13:00-03', 'Motivo fictício')`
	assertConstraint("professional_schedule_block_revisions_block_fk", insertRevision, tenant, otherBlock, professional)
	assertConstraint("professional_schedule_block_revisions_changed_by_fk", insertRevision, tenant, block, outsider)
	insert(insertRevision, tenant, block, professional)
	if err := goose.UpToContext(ctx, database, directory, upcomingIndexVersion); err != nil {
		t.Fatalf("apply upcoming index migration with existing history: %v", err)
	}
	var upcomingIndexExists bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('professional_schedule_blocks_upcoming_by_end_idx') IS NOT NULL`).Scan(&upcomingIndexExists); err != nil || !upcomingIndexExists {
		t.Fatalf("upcoming index was not created: %v", err)
	}
	if err := goose.UpToContext(ctx, database, directory, historyIndexesVersion); err != nil {
		t.Fatalf("apply history indexes with existing blocks and revisions: %v", err)
	}
	assertHistoryIndexes := func(current bool) {
		t.Helper()
		var cancelled, uncancelled, oldHistory, oldUpcoming bool
		err := pool.QueryRow(ctx, `SELECT
			to_regclass('professional_schedule_blocks_cancelled_by_time_idx') IS NOT NULL,
			to_regclass('professional_schedule_blocks_uncancelled_by_end_idx') IS NOT NULL,
			to_regclass('professional_schedule_blocks_history_idx') IS NOT NULL,
			to_regclass('professional_schedule_blocks_upcoming_by_end_idx') IS NOT NULL`).
			Scan(&cancelled, &uncancelled, &oldHistory, &oldUpcoming)
		if err != nil || cancelled != current || uncancelled != current || oldHistory == current || oldUpcoming == current {
			t.Fatalf("unexpected history indexes with migration applied=%v: %v %v %v %v, %v",
				current, cancelled, uncancelled, oldHistory, oldUpcoming, err)
		}
	}
	assertHistoryIndexes(true)
	if err := goose.UpToContext(ctx, database, directory, ongoingIndexVersion); err != nil {
		t.Fatalf("apply ongoing index with existing blocks and revisions: %v", err)
	}
	assertOngoingIndex := func(expected bool) {
		t.Helper()
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT to_regclass('professional_schedule_blocks_ongoing_idx') IS NOT NULL`).Scan(&exists); err != nil || exists != expected {
			t.Fatalf("ongoing index exists=%v, want %v, err=%v", exists, expected, err)
		}
	}
	assertOngoingIndex(true)
	if err := goose.DownToContext(ctx, database, directory, historyIndexesVersion); err != nil {
		t.Fatalf("rollback ongoing index with existing blocks and revisions: %v", err)
	}
	assertOngoingIndex(false)
	if err := goose.DownToContext(ctx, database, directory, upcomingIndexVersion); err != nil {
		t.Fatalf("rollback history indexes with existing blocks and revisions: %v", err)
	}
	assertHistoryIndexes(false)
	if err := goose.DownToContext(ctx, database, directory, blocksVersion); err != nil {
		t.Fatalf("rollback upcoming index while preserving history: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT to_regclass('professional_schedule_blocks_upcoming_by_end_idx') IS NOT NULL`).Scan(&upcomingIndexExists); err != nil || upcomingIndexExists {
		t.Fatalf("upcoming index was not removed: %v", err)
	}
	if err := goose.DownToContext(ctx, database, directory, previousVersion); err == nil || !strings.Contains(err.Error(), "cannot roll back professional schedule blocks") {
		t.Fatalf("rollback with revisions: %v", err)
	}
	var previousEnd, revisedEnd time.Time
	if err := pool.QueryRow(ctx, `SELECT previous_ends_at, ends_at FROM professional_schedule_block_revisions
		WHERE establishment_id = $1 AND block_id = $2`, tenant, block).Scan(&previousEnd, &revisedEnd); err != nil || revisedEnd.Sub(previousEnd) != time.Hour {
		t.Fatalf("revision was lost or changed after failed rollback: %v, %v, %v", previousEnd, revisedEnd, err)
	}

	// These migrations run only against the dedicated schema created by this test.
	const beforeEditConfirmations, editConfirmations = 19, 20
	for range 2 {
		if err := goose.UpToContext(ctx, database, directory, editConfirmations); err != nil {
			t.Fatal(err)
		}
		var revision int64
		if err := pool.QueryRow(ctx, `SELECT revision_number FROM professional_schedule_blocks WHERE establishment_id = $1 AND id = $2`, tenant, block).Scan(&revision); err != nil || revision != 1 {
			t.Fatalf("revision = %d, want the count of preserved edits (1): %v", revision, err)
		}
		if err := goose.DownToContext(ctx, database, directory, beforeEditConfirmations); err != nil {
			t.Fatal(err)
		}
	}
}
