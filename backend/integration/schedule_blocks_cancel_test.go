//go:build integration

package integration_test

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func cancellationPath(professionalID, blockID string) string {
	return scheduleBlockPath(professionalID, blockID) + "/cancellation"
}

func TestScheduleBlockCancelPreservesBlockAndRemainsRepeatable(t *testing.T) {
	app := newTestApplication(t)
	id := createManagementProfessional(t, app)
	input := scheduleBlockInput(t, saoPauloScheduleZone)
	created := decodeScheduleBlock(t, app.request(t, http.MethodPost, scheduleBlocksPath(id), input), http.StatusCreated)
	edited := decodeScheduleBlock(t, app.request(t, http.MethodPatch, scheduleBlockPath(id, created.ID), map[string]string{"reason": "Motivo fictício"}), http.StatusOK)
	marker := scheduleBlockMarker(t, id)
	path := cancellationPath(id, created.ID)
	request := scheduleBlockRequest(t, context.Background(), app, http.MethodPost, path, nil)
	request.Header.Del("X-CSRF-Token")
	assertScheduleError(t, finishScheduleRequest(t, request.Context(), startScheduleRequest(app.client, request)), http.StatusForbidden, "csrf_failed")
	assertScheduleError(t, app.request(t, http.MethodPost, path, map[string]any{}), http.StatusBadRequest, "invalid_request")
	metadata := func() (time.Time, string) {
		t.Helper()
		var at time.Time
		var actor string
		if err := integrationPool.QueryRow(context.Background(), `SELECT cancelled_at, cancelled_by FROM professional_schedule_blocks WHERE id = $1`, created.ID).Scan(&at, &actor); err != nil {
			t.Fatal(err)
		}
		return at, actor
	}
	cancelled := decodeScheduleBlock(t, app.request(t, http.MethodPost, path, nil), http.StatusOK)
	at, actor := metadata()
	var owner string
	if err := integrationPool.QueryRow(context.Background(), `SELECT id FROM users WHERE role = 'owner'`).Scan(&owner); err != nil || owner != actor || at.IsZero() {
		t.Fatalf("unexpected cancellation metadata: %s, %s, %v", at, actor, err)
	}
	retried := decodeScheduleBlock(t, app.request(t, http.MethodPost, path, nil), http.StatusOK)
	again, sameActor := metadata()
	if cancelled.ID != edited.ID || cancelled.Status != "cancelled" || !cancelled.Start.Equal(edited.Start) || !cancelled.End.Equal(edited.End) ||
		cancelled.Reason == nil || *cancelled.Reason != *edited.Reason || retried.ID != cancelled.ID || retried.Status != cancelled.Status ||
		!again.Equal(at) || sameActor != actor || revisionCount(t, created.ID) != 1 || scheduleBlockMarker(t, id) != marker {
		t.Fatalf("cancellation changed interval, metadata, revisions or marker: %+v, %+v", cancelled, retried)
	}
	upcoming := readScheduleBlocks(t, app, id, "")
	history := readScheduleBlocks(t, app, id, "?view=history")
	if len(upcoming.Items) != 0 || len(history.Items) != 1 || history.Items[0].ID != cancelled.ID || history.Items[0].Status != "cancelled" {
		t.Fatalf("cancelled block is not in history only: %+v, %+v", upcoming, history)
	}
}

func TestScheduleBlockCancelRefusesEndedAndAllowsOngoing(t *testing.T) {
	app := newTestApplication(t)
	id := createManagementProfessional(t, app)
	ended := decodeScheduleBlock(t, app.request(t, http.MethodPost, scheduleBlocksPath(id), scheduleBlockInput(t, saoPauloScheduleZone)), http.StatusCreated)
	ongoing := decodeScheduleBlock(t, app.request(t, http.MethodPost, scheduleBlocksPath(id), scheduleBlockInput(t, saoPauloScheduleZone)), http.StatusCreated)
	if _, err := integrationPool.Exec(context.Background(), `UPDATE professional_schedule_blocks
		SET starts_at = now() - interval '2 hours', ends_at = CASE WHEN id = $1 THEN now() - interval '1 hour' ELSE now() + interval '1 hour' END
		WHERE id IN ($1, $2)`, ended.ID, ongoing.ID); err != nil {
		t.Fatal(err)
	}
	assertScheduleError(t, app.request(t, http.MethodPost, cancellationPath(id, ended.ID), nil), http.StatusConflict, "block_read_only")
	if page := readScheduleBlocks(t, app, id, "?view=history"); len(page.Items) != 1 || page.Items[0].Status != "ended" {
		t.Fatalf("refusal changed ended block: %+v", page)
	}
	cancelled := decodeScheduleBlock(t, app.request(t, http.MethodPost, cancellationPath(id, ongoing.ID), nil), http.StatusOK)
	if cancelled.ID != ongoing.ID || cancelled.Status != "cancelled" {
		t.Fatalf("unexpected cancellation of ongoing block: %+v", cancelled)
	}
}

func TestScheduleBlockCancellationAndEditReevaluateUnderLock(t *testing.T) {
	app := newTestApplication(t)
	id := createManagementProfessional(t, app)
	block := decodeScheduleBlock(t, app.request(t, http.MethodPost, scheduleBlocksPath(id), scheduleBlockInput(t, saoPauloScheduleZone)), http.StatusCreated)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	lock, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(context.Background())
	if _, err := lock.Exec(ctx, `SELECT id FROM professional_schedule_blocks WHERE id = $1 FOR UPDATE`, block.ID); err != nil {
		t.Fatal(err)
	}
	cancelling := startScheduleRequest(app.client, scheduleBlockRequest(t, ctx, app, http.MethodPost, cancellationPath(id, block.ID), nil))
	waitForBlockedDatabaseQuery(t, ctx, "LockScheduleBlock")
	editing := startScheduleRequest(app.client, scheduleBlockRequest(t, ctx, app, http.MethodPatch, scheduleBlockPath(id, block.ID), map[string]string{"reason": "Motivo fictício"}))
	waitForBlockedDatabaseQuery(t, ctx, "LockProfessionalUser")
	if err := lock.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	cancelled := decodeScheduleBlock(t, finishScheduleRequest(t, ctx, cancelling), http.StatusOK)
	assertScheduleError(t, finishScheduleRequest(t, ctx, editing), http.StatusConflict, "block_read_only")
	if cancelled.Status != "cancelled" || cancelled.Reason != nil || revisionCount(t, block.ID) != 0 {
		t.Fatalf("concurrent edit modified cancelled block: %+v", cancelled)
	}
}
