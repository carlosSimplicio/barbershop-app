package ratelimit

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"sort"
	"time"

	db "barbershop-app/backend/db/generated"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool, queries: db.New(pool)}
}

func (store *PostgresStore) ReserveRateLimitEvents(ctx context.Context, scope string, policy Policy, keys map[string][]byte, now func() time.Time) ([]int64, time.Duration, error) {
	window, err := policy.maxWindow()
	if err != nil {
		return nil, 0, err
	}
	transaction, err := store.pool.Begin(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("begin rate limit event transaction: %w", err)
	}
	defer func() { _ = transaction.Rollback(ctx) }()
	queries := store.queries.WithTx(transaction)
	dimensions := make([]string, 0, len(keys))
	for dimension := range keys {
		dimensions = append(dimensions, dimension)
	}
	sort.Strings(dimensions)

	locks := &pgx.Batch{}
	for _, dimension := range dimensions {
		locks.Queue("SELECT pg_advisory_xact_lock($1)", advisoryLockID(scope, dimension, keys[dimension]))
	}
	if err := transaction.SendBatch(ctx, locks).Close(); err != nil {
		return nil, 0, fmt.Errorf("lock rate limit keys: %w", err)
	}

	checkedAt, retry, err := checkQuota(ctx, queries, scope, policy, window, keys, now)
	if err != nil || retry > 0 {
		return nil, retry, err
	}

	// Sample admission time after the INSERT table lock, which may have to wait.
	if _, err := transaction.Exec(ctx, "LOCK TABLE auth_login_attempts IN ROW EXCLUSIVE MODE"); err != nil {
		return nil, 0, fmt.Errorf("lock rate limit events for writing: %w", err)
	}
	admittedAt := now().UTC()
	// The locked keys can only lose events from their windows as time advances.
	// Recheck against the earlier cutoff if the wall clock moved backwards.
	if admittedAt.Before(checkedAt) {
		admittedAt, retry, err = checkQuota(ctx, queries, scope, policy, window, keys, now)
		if err != nil || retry > 0 {
			return nil, retry, err
		}
	}

	eventIDs := make([]int64, 0, len(dimensions))
	for _, dimension := range dimensions {
		eventID, err := queries.RecordRateLimitEvent(ctx, db.RecordRateLimitEventParams{
			Scope: scope, Dimension: dimension, KeyHash: keys[dimension], AttemptedAt: rateLimitTimestamp(admittedAt),
		})
		if err != nil {
			return nil, 0, fmt.Errorf("record rate limit event: %w", err)
		}
		eventIDs = append(eventIDs, eventID)
	}
	if err := transaction.Commit(ctx); err != nil {
		return nil, 0, fmt.Errorf("commit rate limit event transaction: %w", err)
	}
	return eventIDs, 0, nil
}

func checkQuota(ctx context.Context, queries *db.Queries, scope string, policy Policy, window time.Duration, keys map[string][]byte, now func() time.Time) (time.Time, time.Duration, error) {
	for readAt := now().UTC(); ; {
		if err := ctx.Err(); err != nil {
			return time.Time{}, 0, err
		}
		retry, err := quotaRetryAfter(ctx, queries, scope, policy, window, keys, readAt)
		if err != nil {
			return time.Time{}, 0, err
		}
		checkedAt := now().UTC()
		if !checkedAt.Before(readAt) {
			// The read already included every event that can still count.
			return checkedAt, max(0, retry-checkedAt.Sub(readAt)), nil
		}
		// With an earlier cutoff, unread events may now count again.
		readAt = checkedAt
	}
}

func quotaRetryAfter(ctx context.Context, queries *db.Queries, scope string, policy Policy, window time.Duration, keys map[string][]byte, at time.Time) (time.Duration, error) {
	cutoff := rateLimitTimestamp(at.Add(-window))
	var longest time.Duration
	for dimension, key := range keys {
		rows, err := queries.ListRateLimitEventsSince(ctx, db.ListRateLimitEventsSinceParams{
			Scope: scope, Dimension: dimension, KeyHash: key, AttemptedAt: cutoff,
		})
		if err != nil {
			return 0, fmt.Errorf("list rate limit events: %w", err)
		}
		// The lookup returns events from newest to oldest.
		newestFirst := make([]time.Time, len(rows))
		for index, row := range rows {
			newestFirst[index] = row.Time
		}
		if duration := retryAfter(newestFirst, at, policy); duration > longest {
			longest = duration
		}
	}
	return longest, nil
}

func (store *PostgresStore) ReleaseRateLimitEvents(ctx context.Context, eventIDs []int64) error {
	if len(eventIDs) == 0 {
		return nil
	}
	if err := store.queries.DeleteRateLimitEventsByIDs(ctx, eventIDs); err != nil {
		return fmt.Errorf("release rate limit events: %w", err)
	}
	return nil
}

func advisoryLockID(scope, dimension string, keyHash []byte) int64 {
	digest := sha256.New()
	_, _ = digest.Write([]byte(scope))
	_, _ = digest.Write([]byte{0})
	_, _ = digest.Write([]byte(dimension))
	_, _ = digest.Write([]byte{0})
	_, _ = digest.Write(keyHash)
	return int64(binary.BigEndian.Uint64(digest.Sum(nil)))
}

func rateLimitTimestamp(value time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: value.UTC(), Valid: true}
}

var _ Store = (*PostgresStore)(nil)
