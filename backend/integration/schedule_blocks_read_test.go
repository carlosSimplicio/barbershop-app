//go:build integration

package integration_test

import (
	"context"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	db "barbershop-app/backend/db/generated"
	api "barbershop-app/backend/openapi/generated"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type scheduleBlockResult struct {
	ID           string    `json:"id"`
	Start        time.Time `json:"starts_at"`
	End          time.Time `json:"ends_at"`
	Status       string    `json:"status"`
	Reason       *string   `json:"reason"`
	OperationKey string    `json:"operation_key"`
}

type scheduleBlocksResult struct {
	ProfessionalID string                `json:"professional_id"`
	TimeZone       string                `json:"time_zone"`
	CanWrite       bool                  `json:"can_write"`
	Limit          int                   `json:"limit"`
	Offset         int                   `json:"offset"`
	HasMore        bool                  `json:"has_more"`
	NextCursor     string                `json:"next_cursor"`
	Items          []scheduleBlockResult `json:"items"`
}

func scheduleBlocksPath(professionalID string) string {
	return "/api/v1/professionals/" + professionalID + "/schedule-blocks"
}

func readScheduleBlocks(t *testing.T, app *testApplication, professionalID, query string) scheduleBlocksResult {
	t.Helper()
	response := app.request(t, http.MethodGet, scheduleBlocksPath(professionalID)+query, nil)
	assertStatus(t, response, http.StatusOK)
	if response.Header.Get("Cache-Control") != "private, no-store" {
		t.Fatal("authenticated schedule blocks can be cached")
	}
	var page scheduleBlocksResult
	decodeJSON(t, response, &page)
	if page.ProfessionalID != professionalID || page.TimeZone != "America/Sao_Paulo" || page.Items == nil {
		t.Fatalf("invalid schedule blocks response: %+v", page)
	}
	return page
}

func TestScheduleBlocksReadOrdersAndPaginatesEachView(t *testing.T) {
	app := newTestApplication(t)
	professionalID := createManagementProfessional(t, app)
	page := readScheduleBlocks(t, app, professionalID, "")
	if len(page.Items) != 0 || !page.CanWrite || page.HasMore || page.Limit != 20 || page.Offset != 0 {
		t.Fatalf("empty page = %+v", page)
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	insert := func(start, end time.Time, cancellation *time.Time, reason *string) string {
		t.Helper()
		var id string
		err := integrationPool.QueryRow(context.Background(), `INSERT INTO professional_schedule_blocks
			(establishment_id, professional_id, starts_at, ends_at, created_by, operation_key, cancelled_at, cancelled_by, reason)
			SELECT p.establishment_id, p.user_id, $2, $3, u.id, gen_random_uuid(), $4,
				CASE WHEN $4::timestamptz IS NOT NULL THEN u.id END, $5
			FROM professionals p JOIN users u ON u.establishment_id = p.establishment_id AND u.role = 'owner'
			WHERE p.user_id = $1 RETURNING id`, professionalID, start, end, cancellation, reason).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	start, end := now.Add(-time.Hour), now.Add(time.Hour)
	reason := "Motivo fictício"
	ongoing := insert(start, end, nil, &reason)
	futureStart := now.Add(time.Hour)
	future1 := insert(futureStart, now.Add(2*time.Hour), nil, nil)
	future2 := insert(futureStart, now.Add(3*time.Hour), nil, nil)
	if future1 > future2 {
		future1, future2 = future2, future1
	}
	ended := insert(now.Add(-2*time.Hour), now, nil, nil)
	cancelledAt := now.Add(-time.Minute)
	cancelled := insert(now.Add(time.Hour), now.Add(2*time.Hour), &cancelledAt, nil)

	assertItems := func(page scheduleBlocksResult, ids, statuses []string) {
		t.Helper()
		gotIDs, gotStatuses := make([]string, 0, len(page.Items)), make([]string, 0, len(page.Items))
		for _, item := range page.Items {
			gotIDs = append(gotIDs, item.ID)
			gotStatuses = append(gotStatuses, item.Status)
		}
		if !reflect.DeepEqual(gotIDs, ids) || !reflect.DeepEqual(gotStatuses, statuses) {
			t.Fatalf("unexpected page items: %+v", page.Items)
		}
	}
	page = readScheduleBlocks(t, app, professionalID, "?limit=2")
	assertItems(page, []string{ongoing, future1}, []string{"ongoing", "upcoming"})
	item := page.Items[0]
	if page.Limit != 2 || !page.HasMore || item.Reason == nil || *item.Reason != reason || !item.Start.Equal(start) || !item.End.Equal(end) || page.Items[1].Reason != nil {
		t.Fatalf("unexpected first page: %+v", page)
	}
	page = readScheduleBlocks(t, app, professionalID, "?limit=2&offset=2")
	assertItems(page, []string{future2}, []string{"upcoming"})
	if page.HasMore || page.Offset != 2 {
		t.Fatalf("unexpected last page: %+v", page)
	}
	page = readScheduleBlocks(t, app, professionalID, "?view=history")
	assertItems(page, []string{ended, cancelled}, []string{"ended", "cancelled"})
	page = readScheduleBlocks(t, app, professionalID, "?view=history&limit=1&offset=1")
	assertItems(page, []string{cancelled}, []string{"cancelled"})
	if page.HasMore || page.Limit != 1 || page.Offset != 1 {
		t.Fatalf("unexpected last history page: %+v", page)
	}
	history := readScheduleBlocks(t, app, professionalID, "?view=history&limit=1")
	if history.NextCursor == "" {
		t.Fatal("first history page did not return a cursor")
	}
	page = readScheduleBlocks(t, app, professionalID, "?view=history&limit=1&offset=1&cursor="+url.QueryEscape(history.NextCursor))
	assertItems(page, []string{cancelled}, []string{"cancelled"})
	if page.HasMore || page.NextCursor != "" {
		t.Fatalf("last history page has a continuation: %+v", page)
	}
	page = readScheduleBlocks(t, app, professionalID, "?offset=100")
	if len(page.Items) != 0 || page.HasMore {
		t.Fatalf("unexpected page after last item: %+v", page)
	}
	for _, scenario := range []struct{ query, field, code string }{
		{"?limit=0", "limit", "invalid_limit"},
		{"?offset=-1", "offset", "invalid_offset"},
		{"?view=unknown", "view", "invalid_view"},
		{"?cursor=invalid", "cursor", "invalid_cursor"},
		{"?cursor=" + url.QueryEscape(history.NextCursor), "cursor", "invalid_cursor"},
	} {
		response := app.request(t, http.MethodGet, scheduleBlocksPath(professionalID)+scenario.query, nil)
		assertStatus(t, response, http.StatusBadRequest)
		var failure api.ErrorResponse
		decodeJSON(t, response, &failure)
		if failure.Code != "validation_failed" || failure.Fields == nil || len(*failure.Fields) != 1 ||
			(*failure.Fields)[0].Field != scenario.field || (*failure.Fields)[0].Code != scenario.code {
			t.Fatalf("unexpected validation response for %s: %+v", scenario.query, failure)
		}
	}

	first := readScheduleBlocks(t, app, professionalID, "?limit=1")
	assertItems(first, []string{ongoing}, []string{"ongoing"})
	if first.NextCursor == "" {
		t.Fatal("first page did not return a cursor")
	}
	// The first item leaves the upcoming view before the reader advances.
	if _, err := integrationPool.Exec(context.Background(),
		"UPDATE professional_schedule_blocks SET ends_at = $2 WHERE id = $1", ongoing, now); err != nil {
		t.Fatal(err)
	}
	page = readScheduleBlocks(t, app, professionalID, "?limit=1&offset=1&cursor="+url.QueryEscape(first.NextCursor))
	assertItems(page, []string{future1}, []string{"upcoming"})
	if page.Offset != 1 || !page.HasMore || page.NextCursor == "" {
		t.Fatalf("unexpected second page: %+v", page)
	}
	page = readScheduleBlocks(t, app, professionalID, "?limit=1&offset=2&cursor="+url.QueryEscape(page.NextCursor))
	assertItems(page, []string{future2}, []string{"upcoming"})
	if page.NextCursor != "" || page.HasMore {
		t.Fatalf("last page has a continuation: %+v", page)
	}

	// An offset page may need more than one candidate from the same index.
	earlierOngoing := insert(now.Add(-3*time.Hour), end, nil, nil)
	laterOngoing := insert(now.Add(-2*time.Hour), end, nil, nil)
	page = readScheduleBlocks(t, app, professionalID, "?limit=1")
	assertItems(page, []string{earlierOngoing}, []string{"ongoing"})
	page = readScheduleBlocks(t, app, professionalID, "?limit=1&offset=1")
	assertItems(page, []string{laterOngoing}, []string{"ongoing"})
	if !page.HasMore || page.NextCursor == "" {
		t.Fatalf("missing continuation from ongoing to future: %+v", page)
	}
	page = readScheduleBlocks(t, app, professionalID, "?limit=1&offset=2&cursor="+url.QueryEscape(page.NextCursor))
	assertItems(page, []string{future1}, []string{"upcoming"})

	// Equal sort instants from different history branches use the same ID tie-break.
	endedAtCancellation := insert(now.Add(-time.Hour), cancelledAt, nil, nil)
	highID, lowID := endedAtCancellation, cancelled
	highStatus, lowStatus := "ended", "cancelled"
	if highID < lowID {
		highID, lowID = lowID, highID
		highStatus, lowStatus = lowStatus, highStatus
	}
	page = readScheduleBlocks(t, app, professionalID, "?view=history&limit=1&offset=2")
	assertItems(page, []string{highID}, []string{highStatus})
	if !page.HasMore || page.NextCursor == "" {
		t.Fatalf("missing continuation for tied history entries: %+v", page)
	}
	page = readScheduleBlocks(t, app, professionalID, "?view=history&limit=1&offset=3&cursor="+url.QueryEscape(page.NextCursor))
	assertItems(page, []string{lowID}, []string{lowStatus})
}

func TestScheduleBlocksOngoingPageFitsSortMemoryWithManyOverlaps(t *testing.T) {
	app := newTestApplication(t)
	professionalID := createManagementProfessional(t, app)
	ctx := context.Background()
	transaction, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer transaction.Rollback(ctx)

	var tenant, professional pgtype.UUID
	if err := transaction.QueryRow(ctx, `SELECT establishment_id, user_id FROM professionals WHERE user_id = $1`, professionalID).Scan(&tenant, &professional); err != nil {
		t.Fatal(err)
	}
	const overlapCount, pageSize = 5_000, 21
	asOf := time.Now().UTC().Truncate(time.Minute)
	reason := strings.Repeat("x", 250)
	if _, err := transaction.Exec(ctx, `INSERT INTO professional_schedule_blocks
		(establishment_id, professional_id, starts_at, ends_at, created_by, operation_key, reason)
		SELECT u.establishment_id, $2, $3::timestamptz - minute * interval '1 minute',
			$3::timestamptz + interval '1 hour', u.id, gen_random_uuid(), $4
		FROM users u CROSS JOIN generate_series(1, $5::int) AS minute
		WHERE u.establishment_id = $1 AND u.role = 'owner'`, tenant, professional, asOf, reason, overlapCount); err != nil {
		t.Fatal(err)
	}
	// A page of sort keys fits in this budget even when the matching block payloads do not.
	if _, err := transaction.Exec(ctx, `SET LOCAL work_mem = '128kB'; SET LOCAL temp_file_limit = 0`); err != nil {
		t.Fatal(err)
	}
	page, err := db.New(transaction).ListProfessionalScheduleBlocks(ctx, db.ListProfessionalScheduleBlocksParams{
		EstablishmentID: tenant,
		ProfessionalID:  professional,
		AsOf:            pgtype.Timestamptz{Time: asOf, Valid: true},
		CursorTime:      pgtype.Timestamptz{InfinityModifier: pgtype.NegativeInfinity, Valid: true},
		CursorID:        pgtype.UUID{Bytes: uuid.Nil, Valid: true},
		CandidateLimit:  pageSize,
		PageSize:        pageSize,
	})
	if err != nil {
		t.Fatalf("read ongoing page within the sort memory budget: %v", err)
	}
	if len(page) != pageSize {
		t.Fatalf("page size = %d, want %d", len(page), pageSize)
	}
	for index, block := range page {
		wantStart := asOf.Add(-time.Duration(overlapCount-index) * time.Minute)
		if !block.StartsAt.Time.Equal(wantStart) || !block.Reason.Valid || block.Reason.String != reason {
			t.Fatalf("unexpected start or reason in block at index %d", index)
		}
	}
}

func TestScheduleBlocksReadScopesTargetAndKeepsExpiredAccess(t *testing.T) {
	app := newTestApplication(t)
	missing := uuid.NewString()
	assertStatus(t, app.request(t, http.MethodGet, scheduleBlocksPath(missing), nil), http.StatusUnauthorized)
	id := createManagementProfessional(t, app)
	colleague := createServicesProfessional(t, app, "Bia", "bia@example.test")
	other := independentClient(t, app)
	otherOwner := defaultOwnerRegistration()
	otherOwner.Email, otherOwner.Slug = "other@example.test", "outro-salao"
	registerAndConfirmOwner(t, other, otherOwner)
	otherID := createServicesProfessional(t, other, "Caio", "caio@example.test")
	if _, err := integrationPool.Exec(context.Background(), `INSERT INTO professional_schedule_blocks
		(establishment_id, professional_id, starts_at, ends_at, created_by, operation_key, reason)
		SELECT establishment_id, user_id, now() + interval '1 day', now() + interval '2 days',
			user_id, gen_random_uuid(), 'Motivo de outro profissional'
		FROM professionals WHERE user_id IN ($1, $2)`, colleague, otherID); err != nil {
		t.Fatal(err)
	}
	if page := readScheduleBlocks(t, app, id, ""); len(page.Items) != 0 {
		t.Fatal("owner received blocks of a different professional")
	}
	var ownerID string
	if err := integrationPool.QueryRow(context.Background(), `SELECT id FROM users WHERE role = 'owner' AND email = $1`, defaultOwnerRegistration().Email).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{otherID, ownerID, missing} {
		assertStatus(t, app.request(t, http.MethodGet, scheduleBlocksPath(target), nil), http.StatusNotFound)
	}
	assertStatus(t, other.request(t, http.MethodGet, scheduleBlocksPath(id), nil), http.StatusNotFound)

	professional := independentClient(t, app)
	loginProfessional(t, professional)
	assertStatus(t, professional.request(t, http.MethodGet, scheduleBlocksPath(id), nil), http.StatusForbidden)
	assertStatus(t, professional.request(t, http.MethodPost, "/api/v1/auth/password/change", map[string]string{"new_password": "senha-definitiva"}), http.StatusNoContent)
	if page := readScheduleBlocks(t, professional, id, ""); !page.CanWrite || len(page.Items) != 0 {
		t.Fatal("professional lost write rights or received blocks of a different professional")
	}
	for _, target := range []string{colleague, otherID, ownerID, missing} {
		assertStatus(t, professional.request(t, http.MethodGet, scheduleBlocksPath(target), nil), http.StatusNotFound)
	}
	expireCatalogTrial(t)
	if page := readScheduleBlocks(t, professional, id, ""); page.CanWrite {
		t.Fatal("professional can write after trial expired")
	}
	if _, err := integrationPool.Exec(context.Background(), `UPDATE users SET active = false WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if page := readScheduleBlocks(t, app, id, "?view=history"); page.CanWrite {
		t.Fatal("owner can write after trial expired")
	}
}
