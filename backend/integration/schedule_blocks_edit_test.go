//go:build integration

package integration_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	api "barbershop-app/backend/openapi/generated"

	"github.com/google/uuid"
)

func scheduleBlockPath(professionalID, blockID string) string {
	return scheduleBlocksPath(professionalID) + "/" + blockID
}

func TestScheduleBlockEditPreservesOmittedFieldsAndRecordsOnlyChanges(t *testing.T) {
	app := newTestApplication(t)
	id := createManagementProfessional(t, app)
	input := scheduleBlockInput(t, saoPauloScheduleZone)
	input["reason"] = "Compromisso fictício"
	created := decodeScheduleBlock(t, app.request(t, http.MethodPost, scheduleBlocksPath(id), input), http.StatusCreated)
	path := scheduleBlockPath(id, created.ID)
	request := scheduleBlockRequest(t, context.Background(), app, http.MethodPatch, path, map[string]any{"reason": nil})
	request.Header.Del("X-CSRF-Token")
	assertScheduleError(t, finishScheduleRequest(t, request.Context(), startScheduleRequest(app.client, request)), http.StatusForbidden, "csrf_failed")
	assertScheduleError(t, app.request(t, http.MethodPatch, path, map[string]any{"starts_at": nil}), http.StatusBadRequest, "validation_failed")
	end := localBlockTime(t, created.End.Add(time.Hour))
	change := map[string]any{"ends_at": end, "reason": nil}
	for range 2 {
		edited := decodeScheduleBlock(t, app.request(t, http.MethodPatch, path, change), http.StatusOK)
		if edited.ID != created.ID || !edited.Start.Equal(created.Start) || edited.End.Sub(created.End) != time.Hour || edited.Reason != nil {
			t.Fatalf("invalid edited response: %+v", edited)
		}
	}
	var oldEnd, newEnd time.Time
	var oldReason, changedBy string
	var reason *string
	if err := integrationPool.QueryRow(context.Background(), `SELECT previous_ends_at, ends_at, previous_reason, reason, changed_by
		FROM professional_schedule_block_revisions WHERE block_id = $1`, created.ID).Scan(&oldEnd, &newEnd, &oldReason, &reason, &changedBy); err != nil {
		t.Fatal(err)
	}
	var actor string
	if err := integrationPool.QueryRow(context.Background(), `SELECT created_by FROM professional_schedule_blocks WHERE id = $1`, created.ID).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	if !oldEnd.Equal(created.End) || newEnd.Sub(oldEnd) != time.Hour || oldReason != *created.Reason || reason != nil || changedBy != actor || revisionCount(t, created.ID) != 1 {
		t.Fatal("history did not preserve the change and its author exactly once")
	}
	assertScheduleError(t, app.request(t, http.MethodPatch, scheduleBlockPath(id, uuid.NewString()), change), http.StatusNotFound, "not_found")
	colleague := createServicesProfessional(t, app, "Bia", "bia@example.test")
	assertScheduleError(t, app.request(t, http.MethodPatch, scheduleBlockPath(colleague, created.ID), change), http.StatusNotFound, "not_found")
}

func localBlockTime(t *testing.T, instant time.Time) string {
	t.Helper()
	location, err := time.LoadLocation(saoPauloScheduleZone)
	if err != nil {
		t.Fatal(err)
	}
	return instant.In(location).Format(time.RFC3339)
}

func revisionCount(t *testing.T, blockID string) int {
	t.Helper()
	var count int
	if err := integrationPool.QueryRow(context.Background(), `SELECT count(*) FROM professional_schedule_block_revisions WHERE block_id = $1`, blockID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestScheduleBlockEditReevaluatesStatusAfterRowWait(t *testing.T) {
	app := newTestApplication(t)
	id := createManagementProfessional(t, app)
	created := decodeScheduleBlock(t, app.request(t, http.MethodPost, scheduleBlocksPath(id), scheduleBlockInput(t, saoPauloScheduleZone)), http.StatusCreated)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	lock, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(context.Background())
	// The stored interval reaches its start while the HTTP mutation is waiting.
	startsAt := time.Now().UTC().Truncate(time.Microsecond).Add(2 * time.Second)
	if _, err := lock.Exec(ctx, `UPDATE professional_schedule_blocks SET starts_at = $2 WHERE id = $1`, created.ID, startsAt); err != nil {
		t.Fatal(err)
	}
	path := scheduleBlockPath(id, created.ID)
	pending := startScheduleRequest(app.client, scheduleBlockRequest(t, ctx, app, http.MethodPatch, path, map[string]any{"starts_at": localBlockTime(t, created.Start.Add(time.Minute))}))
	waitForBlockedDatabaseQuery(t, ctx, "LockScheduleBlock")
	wait := time.Until(startsAt)
	if wait <= 0 {
		t.Fatal("edit was not observed waiting before the start of the block")
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := lock.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	response := finishScheduleRequest(t, ctx, pending)
	assertStatus(t, response, http.StatusConflict)
	var conflict api.ProfessionalScheduleBlockEditConflict
	decodeJSON(t, response, &conflict)
	if conflict.Code != "block_started" || conflict.CurrentStart == nil || !conflict.CurrentStart.Equal(startsAt) ||
		conflict.CurrentEnd == nil || !conflict.CurrentEnd.Equal(created.End) {
		t.Fatalf("conflict did not return the current interval: %+v", conflict)
	}
	if revisionCount(t, created.ID) != 0 {
		t.Fatal("refused edit added a revision")
	}
	end := time.Now().UTC().Truncate(time.Minute).Add(time.Hour)
	ongoing := decodeScheduleBlock(t, app.request(t, http.MethodPatch, path, map[string]any{"ends_at": localBlockTime(t, end), "reason": "Novo motivo"}), http.StatusOK)
	if ongoing.Status != "ongoing" || !ongoing.Start.Equal(startsAt) || !ongoing.End.Equal(end) || ongoing.Reason == nil || *ongoing.Reason != "Novo motivo" {
		t.Fatalf("unexpected ongoing edit result: %+v", ongoing)
	}
	if _, err := integrationPool.Exec(ctx, `UPDATE professional_schedule_blocks
		SET starts_at = now() - interval '1 hour', ends_at = now() - interval '1 minute' WHERE id = $1`, created.ID); err != nil {
		t.Fatal(err)
	}
	assertScheduleError(t, app.request(t, http.MethodPatch, path, map[string]any{"reason": nil}), http.StatusConflict, "block_read_only")
	if _, err := integrationPool.Exec(ctx, `UPDATE professional_schedule_blocks
		SET cancelled_at = now(), cancelled_by = created_by, ends_at = now() + interval '1 hour' WHERE id = $1`, created.ID); err != nil {
		t.Fatal(err)
	}
	assertScheduleError(t, app.request(t, http.MethodPatch, path, map[string]any{"reason": nil}), http.StatusConflict, "block_read_only")
	if revisionCount(t, created.ID) != 1 {
		t.Fatal("refused edit changed history")
	}
}

func TestScheduleBlockEditRollsBackWhenRevisionFails(t *testing.T) {
	app := newTestApplication(t)
	id := createManagementProfessional(t, app)
	created := decodeScheduleBlock(t, app.request(t, http.MethodPost, scheduleBlocksPath(id), scheduleBlockInput(t, saoPauloScheduleZone)), http.StatusCreated)
	ctx := context.Background()
	if _, err := integrationPool.Exec(ctx, `ALTER TABLE professional_schedule_block_revisions ADD CONSTRAINT reject_test_schedule_block_revision CHECK (reason IS NULL)`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := integrationPool.Exec(context.Background(), `ALTER TABLE professional_schedule_block_revisions DROP CONSTRAINT reject_test_schedule_block_revision`); err != nil {
			t.Error(err)
		}
	})
	path := scheduleBlockPath(id, created.ID)
	assertScheduleError(t, app.request(t, http.MethodPatch, path, map[string]any{"reason": "Rascunho fictício"}), http.StatusInternalServerError, "internal_error")
	page := readScheduleBlocks(t, app, id, "")
	if len(page.Items) != 1 || page.Items[0].Reason != nil || revisionCount(t, created.ID) != 0 {
		t.Fatalf("revision failure left a partial edit: %+v", page)
	}
}
