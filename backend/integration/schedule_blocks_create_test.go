//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

const saoPauloScheduleZone = "America/Sao_Paulo"

func scheduleBlockInput(t *testing.T, zone string) map[string]any {
	t.Helper()
	location, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	tomorrow := time.Now().In(location).AddDate(0, 0, 1)
	start := time.Date(tomorrow.Year(), tomorrow.Month(), tomorrow.Day(), 0, 0, 0, 0, location)
	return map[string]any{
		"time_zone": zone, "operation_key": uuid.NewString(),
		"starts_at": start.Format(time.RFC3339), "ends_at": start.AddDate(0, 0, 2).Format(time.RFC3339),
	}
}

func scheduleBlockRequest(t *testing.T, ctx context.Context, app *testApplication, method, path string, input any) *http.Request {
	t.Helper()
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		body = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, app.server.URL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("Origin", trustedOrigin)
	request.Header.Set("X-CSRF-Token", app.cookie(t, csrfCookieName).Value)
	return request
}

func decodeScheduleBlock(t *testing.T, response *http.Response, status int) scheduleBlockResult {
	t.Helper()
	assertStatus(t, response, status)
	if response.Header.Get("Cache-Control") != "private, no-store" {
		t.Fatal("authenticated schedule block can be cached")
	}
	var block scheduleBlockResult
	decodeJSON(t, response, &block)
	if _, err := uuid.Parse(block.ID); err != nil || !block.End.After(block.Start) {
		t.Fatalf("invalid schedule block: %+v", block)
	}
	return block
}

func scheduleBlockMarker(t *testing.T, id string) sql.NullTime {
	t.Helper()
	var marker sql.NullTime
	err := integrationPool.QueryRow(context.Background(), `SELECT e.operational_data_started_at
		FROM professionals p JOIN establishments e ON e.id = p.establishment_id
		WHERE p.user_id = $1`, id).Scan(&marker)
	if err != nil {
		t.Fatal(err)
	}
	return marker
}

func TestScheduleBlockCreateReusesOperationAfterAnEdit(t *testing.T) {
	app := newTestApplication(t)
	id := createManagementProfessional(t, app)
	path := scheduleBlocksPath(id)
	input := scheduleBlockInput(t, saoPauloScheduleZone)
	input["reason"] = "  Compromisso fictício  "
	created := decodeScheduleBlock(t, app.request(t, http.MethodPost, path, input), http.StatusCreated)
	if created.OperationKey != input["operation_key"] || created.Status != "upcoming" ||
		created.Reason == nil || *created.Reason != "Compromisso fictício" || created.End.Sub(created.Start) != 48*time.Hour {
		t.Fatalf("creation response = %+v", created)
	}
	marker := scheduleBlockMarker(t, id)
	if !marker.Valid {
		t.Fatal("creation did not fix the establishment time zone")
	}
	editedReason := "Motivo atualizado"
	edited := decodeScheduleBlock(t, app.request(t, http.MethodPatch, scheduleBlockPath(id, created.ID), map[string]string{"reason": editedReason}), http.StatusOK)
	retried := decodeScheduleBlock(t, app.request(t, http.MethodPost, path, input), http.StatusCreated)
	if retried.OperationKey != created.OperationKey || retried.ID != created.ID || !retried.Start.Equal(created.Start) ||
		!retried.End.Equal(created.End) || retried.Reason == nil || *retried.Reason != editedReason {
		t.Fatalf("retry returned a different block: %+v", retried)
	}
	page := readScheduleBlocks(t, app, id, "")
	if len(page.Items) != 1 || page.Items[0].ID != created.ID || edited.OperationKey != "" || page.Items[0].OperationKey != "" {
		t.Fatalf("expected one block and no operation key outside the POST response: %+v", page)
	}
	input["operation_key"], input["reason"] = uuid.NewString(), "  "
	second := decodeScheduleBlock(t, app.request(t, http.MethodPost, path, input), http.StatusCreated)
	if second.OperationKey != input["operation_key"] || second.ID == created.ID || second.Reason != nil ||
		len(readScheduleBlocks(t, app, id, "").Items) != 2 || scheduleBlockMarker(t, id) != marker {
		t.Fatalf("deliberate overlap not preserved or marker changed: %+v", second)
	}
	assertStatus(t, app.request(t, http.MethodPatch, "/api/v1/establishment/settings", map[string]string{"time_zone": "America/Manaus"}), http.StatusConflict)
}

func TestScheduleBlockCreateChecksAuthorizationAndCSRF(t *testing.T) {
	app := newTestApplication(t)
	id := createManagementProfessional(t, app)
	colleague := createServicesProfessional(t, app, "Bia", "bia@example.test")
	path := scheduleBlocksPath(id)
	input := scheduleBlockInput(t, saoPauloScheduleZone)
	for _, header := range []string{"Origin", "X-CSRF-Token"} {
		request := scheduleBlockRequest(t, context.Background(), app, http.MethodPost, path, input)
		request.Header.Del(header)
		assertScheduleError(t, finishScheduleRequest(t, request.Context(), startScheduleRequest(app.client, request)), http.StatusForbidden, "csrf_failed")
	}
	assertScheduleError(t, app.request(t, http.MethodPost, scheduleBlocksPath(uuid.NewString()), input), http.StatusNotFound, "not_found")
	other := independentClient(t, app)
	otherOwner := defaultOwnerRegistration()
	otherOwner.Email, otherOwner.Slug = "other@example.test", "outro-salao"
	registerAndConfirmOwner(t, other, otherOwner)
	assertScheduleError(t, other.request(t, http.MethodPost, path, input), http.StatusNotFound, "not_found")
	professional := independentClient(t, app)
	loginProfessional(t, professional)
	assertScheduleError(t, professional.request(t, http.MethodPost, path, input), http.StatusForbidden, "password_change_required")
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/password/change", map[string]string{"new_password": "senha-definitiva"}), http.StatusNoContent)
	assertScheduleError(t, professional.request(t, http.MethodPost, scheduleBlocksPath(colleague), input), http.StatusNotFound, "not_found")
	if _, err := integrationPool.Exec(context.Background(), `UPDATE users SET active = false WHERE id = $1`, colleague); err != nil {
		t.Fatal(err)
	}
	decodeScheduleBlock(t, app.request(t, http.MethodPost, scheduleBlocksPath(colleague), input), http.StatusCreated)
	decodeScheduleBlock(t, professional.request(t, http.MethodPost, path, input), http.StatusCreated)
	expireCatalogTrial(t)
	assertScheduleError(t, professional.request(t, http.MethodPost, path, input), http.StatusForbidden, "read_only")
}

func TestScheduleBlockCreateRevalidatesAfterWaitingForEstablishment(t *testing.T) {
	for _, change := range []string{"time_zone", "trial"} {
		t.Run(change, func(t *testing.T) {
			app := newTestApplication(t)
			id := createManagementProfessional(t, app)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			lock, err := integrationPool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer lock.Rollback(context.Background())
			var tenant string
			if err := lock.QueryRow(ctx, `SELECT e.id FROM establishments e JOIN professionals p ON p.establishment_id = e.id
				WHERE p.user_id = $1 FOR UPDATE OF e`, id).Scan(&tenant); err != nil {
				t.Fatal(err)
			}
			request := scheduleBlockRequest(t, ctx, app, http.MethodPost, scheduleBlocksPath(id), scheduleBlockInput(t, saoPauloScheduleZone))
			pending := startScheduleRequest(app.client, request)
			waitForBlockedDatabaseQuery(t, ctx, "LockEstablishmentOperationalWrite")
			status, code := http.StatusForbidden, "read_only"
			if change == "time_zone" {
				if _, err := lock.Exec(ctx, `UPDATE establishments SET time_zone = 'America/Manaus' WHERE id = $1`, tenant); err != nil {
					t.Fatal(err)
				}
				status, code = http.StatusConflict, "time_zone_changed"
			} else {
				expireCatalogTrial(t)
			}
			if err := lock.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			assertScheduleError(t, finishScheduleRequest(t, ctx, pending), status, code)
			assertNoScheduleBlocks(t, id)
		})
	}
}

func assertNoScheduleBlocks(t *testing.T, professionalID string) {
	t.Helper()
	var count int
	if err := integrationPool.QueryRow(context.Background(), `SELECT count(*) FROM professional_schedule_blocks WHERE professional_id = $1`, professionalID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("stored block count = %d, err = %v", count, err)
	}
	if marker := scheduleBlockMarker(t, professionalID); marker.Valid {
		t.Fatalf("unexpected operational marker = %+v", marker)
	}
}

func TestScheduleBlockCreateRollsBackIfMarkerWriteFails(t *testing.T) {
	app := newTestApplication(t)
	id := createManagementProfessional(t, app)
	ctx := context.Background()
	if _, err := integrationPool.Exec(ctx, `ALTER TABLE establishments ADD CONSTRAINT reject_test_schedule_block_marker
		CHECK (operational_data_started_at IS NULL)`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := integrationPool.Exec(ctx, `ALTER TABLE establishments DROP CONSTRAINT reject_test_schedule_block_marker`); err != nil {
			t.Error(err)
		}
	})
	input := scheduleBlockInput(t, saoPauloScheduleZone)
	input["reason"] = strings.Repeat("á", 250)
	assertScheduleError(t, app.request(t, http.MethodPost, scheduleBlocksPath(id), input), http.StatusInternalServerError, "internal_error")
	assertNoScheduleBlocks(t, id)
}

func TestScheduleBlockCreateRejectsOversizedStreamingBody(t *testing.T) {
	app := newTestApplication(t)
	id := createManagementProfessional(t, app)
	input := scheduleBlockInput(t, saoPauloScheduleZone)
	request := scheduleBlockRequest(t, context.Background(), app, http.MethodPost, scheduleBlocksPath(id), input)
	request.Body = io.NopCloser(io.MultiReader(request.Body, strings.NewReader(strings.Repeat(" ", 8*1024))))
	request.ContentLength = -1
	assertScheduleError(t, finishScheduleRequest(t, request.Context(), startScheduleRequest(app.client, request)), http.StatusRequestEntityTooLarge, "request_too_large")
	assertNoScheduleBlocks(t, id)
}

func TestScheduleBlockCreateSerializesConcurrentAttempts(t *testing.T) {
	app := newTestApplication(t)
	id := createManagementProfessional(t, app)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	lock, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(context.Background())
	if _, err := lock.Exec(ctx, `SELECT id FROM users WHERE id = $1 FOR UPDATE`, id); err != nil {
		t.Fatal(err)
	}
	path := scheduleBlocksPath(id)
	input := scheduleBlockInput(t, saoPauloScheduleZone)
	first := startScheduleRequest(app.client, scheduleBlockRequest(t, ctx, app, http.MethodPost, path, input))
	second := startScheduleRequest(app.client, scheduleBlockRequest(t, ctx, app, http.MethodPost, path, input))
	waitForBlockedDatabaseQueryCount(t, ctx, "LockProfessionalUser", 2)
	if err := lock.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	one := decodeScheduleBlock(t, finishScheduleRequest(t, ctx, first), http.StatusCreated)
	two := decodeScheduleBlock(t, finishScheduleRequest(t, ctx, second), http.StatusCreated)
	if one.ID != two.ID || len(readScheduleBlocks(t, app, id, "").Items) != 1 {
		t.Fatalf("concurrent operations created multiple blocks: %s, %s", one.ID, two.ID)
	}
}

func TestScheduleBlockCreateRejectsCredentialChangeDuringSelfWrite(t *testing.T) {
	app := newTestApplication(t)
	id := createManagementProfessional(t, app)
	professional := independentClient(t, app)
	loginProfessional(t, professional)
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/password/change", map[string]string{"new_password": "senha-definitiva"}), http.StatusNoContent)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	lock, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(context.Background())
	if _, err := lock.Exec(ctx, `UPDATE users SET credential_version = credential_version + 1 WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	request := scheduleBlockRequest(t, ctx, professional, http.MethodPost, scheduleBlocksPath(id), scheduleBlockInput(t, saoPauloScheduleZone))
	pending := startScheduleRequest(professional.client, request)
	waitForBlockedDatabaseQuery(t, ctx, "LockProfessionalUser")
	if err := lock.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	assertScheduleError(t, finishScheduleRequest(t, ctx, pending), http.StatusUnauthorized, "authentication_required")
	assertNoScheduleBlocks(t, id)
}

func TestScheduleBlockCreateSerializesWithHTTPTimeZoneUpdate(t *testing.T) {
	app := newTestApplication(t)
	id := createManagementProfessional(t, app)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := integrationPool.Exec(ctx, `
		CREATE FUNCTION gate_test_schedule_block_insert() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			PERFORM pg_advisory_xact_lock(874638);
			RETURN NEW;
		END;
		$$;
		CREATE TRIGGER gate_test_schedule_block_insert BEFORE INSERT ON professional_schedule_blocks
			FOR EACH ROW EXECUTE FUNCTION gate_test_schedule_block_insert()
	`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := integrationPool.Exec(context.Background(), `
			DROP TRIGGER gate_test_schedule_block_insert ON professional_schedule_blocks;
			DROP FUNCTION gate_test_schedule_block_insert()
		`); err != nil {
			t.Error(err)
		}
	})
	gate, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback(context.Background())
	if _, err := gate.Exec(ctx, `SELECT pg_advisory_xact_lock(874638)`); err != nil {
		t.Fatal(err)
	}
	creating := startScheduleRequest(app.client, scheduleBlockRequest(t, ctx, app, http.MethodPost, scheduleBlocksPath(id), scheduleBlockInput(t, saoPauloScheduleZone)))
	waitForBlockedDatabaseQuery(t, ctx, "InsertScheduleBlock")
	changingZone := startScheduleRequest(app.client, scheduleBlockRequest(t, ctx, app, http.MethodPatch, "/api/v1/establishment/settings", map[string]string{"time_zone": "America/Manaus"}))
	waitForBlockedDatabaseQuery(t, ctx, "LockEstablishmentOperationalWrite")
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	created := decodeScheduleBlock(t, finishScheduleRequest(t, ctx, creating), http.StatusCreated)
	assertStatus(t, finishScheduleRequest(t, ctx, changingZone), http.StatusConflict)
	page := readScheduleBlocks(t, app, id, "")
	if len(page.Items) != 1 || page.Items[0].ID != created.ID || !scheduleBlockMarker(t, id).Valid {
		t.Fatalf("zone update affected confirmed block: %+v", page)
	}
}
