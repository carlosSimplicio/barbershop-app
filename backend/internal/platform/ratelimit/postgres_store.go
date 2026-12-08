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

func (store *PostgresStore) ReserveRateLimitEvents(ctx context.Context, scope string, buckets map[string]Bucket, now func() time.Time) ([]int64, time.Duration, error) {
	windows := make(map[string]time.Duration, len(buckets))
	dimensions := make([]string, 0, len(buckets))
	for dimension, bucket := range buckets {
		window, err := bucket.Policy.maxWindow()
		if err != nil {
			return nil, 0, err
		}
		windows[dimension] = window
		dimensions = append(dimensions, dimension)
	}
	sort.Strings(dimensions)
	transaction, err := store.pool.Begin(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("begin rate limit event transaction: %w", err)
	}
	defer func() { _ = transaction.Rollback(ctx) }()
	queries := store.queries.WithTx(transaction)

	locks := &pgx.Batch{}
	for _, dimension := range dimensions {
		locks.Queue("SELECT pg_advisory_xact_lock($1)", advisoryLockID(scope, dimension, buckets[dimension].KeyHash))
	}
	if err := transaction.SendBatch(ctx, locks).Close(); err != nil {
		return nil, 0, fmt.Errorf("lock rate limit keys: %w", err)
	}

	// Use one decision time for the window, Retry-After, and any reserved events.
	decisionAt := now().UTC()
	retry, err := quotaRetryAfter(ctx, queries, scope, buckets, windows, decisionAt)
	if err != nil || retry > 0 {
		return nil, retry, err
	}

	eventIDs := make([]int64, 0, len(dimensions))
	for _, dimension := range dimensions {
		eventID, err := queries.RecordRateLimitEvent(ctx, db.RecordRateLimitEventParams{
			Scope: scope, Dimension: dimension, KeyHash: buckets[dimension].KeyHash, AttemptedAt: rateLimitTimestamp(decisionAt),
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

func quotaRetryAfter(ctx context.Context, queries *db.Queries, scope string, buckets map[string]Bucket, windows map[string]time.Duration, at time.Time) (time.Duration, error) {
	var longest time.Duration
	for dimension, bucket := range buckets {
		cutoff := rateLimitTimestamp(at.Add(-windows[dimension]))
		rows, err := queries.ListRateLimitEventsSince(ctx, db.ListRateLimitEventsSinceParams{
			Scope: scope, Dimension: dimension, KeyHash: bucket.KeyHash, AttemptedAt: cutoff,
		})
		if err != nil {
			return 0, fmt.Errorf("list rate limit events: %w", err)
		}
		// The lookup returns events from newest to oldest.
		newestFirst := make([]time.Time, len(rows))
		for index, row := range rows {
			newestFirst[index] = row.Time
		}
		if duration := retryAfter(newestFirst, at, bucket.Policy); duration > longest {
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
