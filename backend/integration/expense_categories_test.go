//go:build integration

package integration_test

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	api "barbershop-app/backend/openapi/generated"

	"github.com/google/uuid"
)

const expenseCategoriesPath = "/api/v1/expense-categories"

type expenseCategoryBody struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
}

type expenseCategoriesBody struct {
	Categories []expenseCategoryBody `json:"categories"`
	CanWrite   bool                  `json:"can_write"`
}

func readExpenseCategories(t *testing.T, app *testApplication) expenseCategoriesBody {
	t.Helper()
	response := app.request(t, http.MethodGet, expenseCategoriesPath, nil)
	assertStatus(t, response, http.StatusOK)
	assertAvailabilityNoStore(t, response)
	var body expenseCategoriesBody
	decodeJSON(t, response, &body)
	return body
}

func customExpenseCategories(t *testing.T, app *testApplication) []expenseCategoryBody {
	t.Helper()
	custom := []expenseCategoryBody{}
	for _, category := range readExpenseCategories(t, app).Categories {
		if category.Kind == "custom" {
			custom = append(custom, category)
		}
	}
	return custom
}

func decodeExpenseCategory(t *testing.T, response *http.Response, status int) expenseCategoryBody {
	t.Helper()
	assertStatus(t, response, status)
	assertAvailabilityNoStore(t, response)
	var category expenseCategoryBody
	decodeJSON(t, response, &category)
	return category
}

func addExpenseCategory(t *testing.T, owner *testApplication, name string) expenseCategoryBody {
	t.Helper()
	return decodeExpenseCategory(t, owner.request(t, http.MethodPost, expenseCategoriesPath, map[string]any{"name": name}), http.StatusCreated)
}

func assertExpenseFieldError(t *testing.T, response *http.Response, status int, code, field, fieldCode string) {
	t.Helper()
	assertStatus(t, response, status)
	var failure api.ErrorResponse
	decodeJSON(t, response, &failure)
	if failure.Code != code || failure.Fields == nil || len(*failure.Fields) != 1 || (*failure.Fields)[0].Field != field || (*failure.Fields)[0].Code != fieldCode {
		t.Fatalf("failure = %+v, want %s with %s in %s", failure, code, fieldCode, field)
	}
}

func newNeighborOwner(t *testing.T, owner *testApplication) *testApplication {
	t.Helper()
	neighbor := independentClient(t, owner)
	registration := defaultOwnerRegistration()
	registration.Slug, registration.Email = "despesas-vizinho", "despesas-vizinho@example.test"
	registerAndConfirmOwner(t, neighbor, registration)
	return neighbor
}

func TestOwnerManagesExpenseCategories(t *testing.T) {
	owner := newTestApplication(t)
	registerAndConfirmOwner(t, owner, defaultOwnerRegistration())
	initial := readExpenseCategories(t, owner)
	if !initial.CanWrite || len(initial.Categories) != 9 ||
		initial.Categories[0] != (expenseCategoryBody{ID: "rent", Kind: "default", Name: "Aluguel", Active: true}) ||
		initial.Categories[8] != (expenseCategoryBody{ID: "other", Kind: "default", Name: "Outros", Active: true}) {
		t.Fatalf("unexpected default categories: %+v", initial)
	}

	uniforms := addExpenseCategory(t, owner, "  Uniformes ")
	if uuid.Validate(uniforms.ID) != nil || uniforms.Kind != "custom" || uniforms.Name != "Uniformes" || !uniforms.Active {
		t.Fatalf("unexpected category: %+v", uniforms)
	}
	coffee := addExpenseCategory(t, owner, "Café")
	water := addExpenseCategory(t, owner, "Água mineral")
	if custom := customExpenseCategories(t, owner); !reflect.DeepEqual(custom, []expenseCategoryBody{water, coffee, uniforms}) {
		t.Fatalf("unexpected order: %+v", custom)
	}

	path := expenseCategoriesPath + "/" + uniforms.ID
	for _, change := range []struct {
		body   map[string]any
		name   string
		active bool
	}{
		{map[string]any{"active": false}, "Uniformes", false},
		{map[string]any{"active": false}, "Uniformes", false},
		{map[string]any{"name": "UNIFORMES"}, "UNIFORMES", false},
		{map[string]any{"name": "Roupas", "active": true}, "Roupas", true},
		{map[string]any{"name": "Roupas"}, "Roupas", true},
	} {
		updated := decodeExpenseCategory(t, owner.request(t, http.MethodPatch, path, change.body), http.StatusOK)
		if updated != (expenseCategoryBody{ID: uniforms.ID, Kind: "custom", Name: change.name, Active: change.active}) {
			t.Fatalf("change %v returned %+v", change.body, updated)
		}
	}
	// The name is free again after the rename.
	addExpenseCategory(t, owner, "Uniformes")

	var started bool
	if err := integrationPool.QueryRow(t.Context(), "SELECT operational_data_started_at IS NOT NULL FROM establishments WHERE id = $1", authenticatedEstablishmentID(t, owner)).Scan(&started); err != nil || started {
		t.Fatalf("categories must not lock the time zone: started=%v err=%v", started, err)
	}
}

func TestExpenseCategoryNamesAreUniqueInTheEstablishment(t *testing.T) {
	owner := newTestApplication(t)
	registerAndConfirmOwner(t, owner, defaultOwnerRegistration())
	coffee := addExpenseCategory(t, owner, "Café da manhã")
	assertStatus(t, owner.request(t, http.MethodPatch, expenseCategoriesPath+"/"+coffee.ID, map[string]any{"active": false}), http.StatusOK)
	other := addExpenseCategory(t, owner, "Lavanderia")

	// The last two names differ from existing ones only by case or by how the accent is encoded.
	for _, name := range []string{"aluguel", " ÁGUA ", "MANUTENÇÃO", "Café da manhã", "CAFÉ DA MANHÃ", "Café da manhã"} {
		assertExpenseFieldError(t, owner.request(t, http.MethodPost, expenseCategoriesPath, map[string]any{"name": name}), http.StatusConflict, "category_name_unavailable", "name", "category_name_unavailable")
		assertExpenseFieldError(t, owner.request(t, http.MethodPatch, expenseCategoriesPath+"/"+other.ID, map[string]any{"name": name}), http.StatusConflict, "category_name_unavailable", "name", "category_name_unavailable")
	}
	if custom := customExpenseCategories(t, owner); len(custom) != 2 || custom[1] != other {
		t.Fatalf("refused names changed the categories: %+v", custom)
	}

	neighbor := newNeighborOwner(t, owner)
	addExpenseCategory(t, neighbor, "Café da manhã")
	if custom := customExpenseCategories(t, neighbor); len(custom) != 1 {
		t.Fatalf("categories leaked between establishments: %+v", custom)
	}
	assertScheduleError(t, neighbor.request(t, http.MethodPatch, expenseCategoriesPath+"/"+other.ID, map[string]any{"name": "Invadida"}), http.StatusNotFound, "not_found")
	assertScheduleError(t, owner.request(t, http.MethodPatch, expenseCategoriesPath+"/"+uuid.NewString(), map[string]any{"active": true}), http.StatusNotFound, "not_found")
}

func TestConcurrentExpenseCategoriesKeepOneName(t *testing.T) {
	owner := newTestApplication(t)
	registerAndConfirmOwner(t, owner, defaultOwnerRegistration())
	establishment := authenticatedEstablishmentID(t, owner)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	// Both requests check the name before either can insert it.
	gate, err := integrationPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Rollback(context.Background())
	if _, err := gate.Exec(ctx, "LOCK TABLE expense_categories IN SHARE MODE"); err != nil {
		t.Fatal(err)
	}
	fixture := publicBookingFixture{owner: owner, anonymous: owner}
	start := func(name string) <-chan scheduleRequestResult {
		request := operationalBookingRequest(t, ctx, fixture, map[string]any{"name": name})
		request.URL.Path = expenseCategoriesPath
		return startScheduleRequest(owner.client, request)
	}
	first, second := start("Café"), start("CAFÉ")
	waitForBlockedDatabaseQueryCount(t, ctx, "CreateExpenseCategory", 2)
	if err := gate.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	statuses := map[int]int{finishScheduleRequest(t, ctx, first).StatusCode: 1}
	statuses[finishScheduleRequest(t, ctx, second).StatusCode]++
	if statuses[http.StatusCreated] != 1 || statuses[http.StatusConflict] != 1 {
		t.Fatalf("unexpected statuses: %v", statuses)
	}
	var count int
	if err := integrationPool.QueryRow(ctx, "SELECT count(*) FROM expense_categories WHERE establishment_id = $1", establishment).Scan(&count); err != nil || count != 1 {
		t.Fatalf("categories=%d err=%v", count, err)
	}
}

func TestExpenseCategoriesEnforceScopeAndInput(t *testing.T) {
	fixture := newPublicBookingFixture(t)
	category := addExpenseCategory(t, fixture.owner, "Uniformes")
	path := expenseCategoriesPath + "/" + category.ID
	professional := agendaProfessional(t, fixture.owner, "pro@"+fixture.pair.slug+".example.test")
	for _, response := range []*http.Response{
		professional.request(t, http.MethodGet, expenseCategoriesPath, nil),
		professional.request(t, http.MethodPost, expenseCategoriesPath, map[string]any{"name": "Minha"}),
		professional.request(t, http.MethodPatch, path, map[string]any{"active": false}),
	} {
		assertScheduleError(t, response, http.StatusForbidden, "forbidden")
	}
	assertScheduleError(t, fixture.anonymous.request(t, http.MethodGet, expenseCategoriesPath, nil), http.StatusUnauthorized, "authentication_required")

	for _, name := range []any{nil, "", 1} {
		assertExpenseFieldError(t, fixture.owner.request(t, http.MethodPatch, path, map[string]any{"name": name}), http.StatusBadRequest, "validation_failed", "name", "invalid_name")
	}
	assertExpenseFieldError(t, fixture.owner.request(t, http.MethodPatch, path, map[string]any{"active": nil}), http.StatusBadRequest, "validation_failed", "active", "invalid_status")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, expenseCategoriesPath, map[string]any{"name": strings.Repeat("a", 9000)}), http.StatusRequestEntityTooLarge, "request_too_large")
	for _, body := range []any{nil, map[string]any{}, map[string]any{"name": nil}, map[string]any{"name": " "}, map[string]any{"name": 1}, map[string]any{"name": "a\x00"},
		map[string]any{"name": strings.Repeat("á", 61)}, map[string]any{"name": "Válida", "active": true}} {
		assertStatus(t, fixture.owner.request(t, http.MethodPost, expenseCategoriesPath, body), http.StatusBadRequest)
	}
	for _, body := range []any{map[string]any{}, map[string]any{"name": nil}, map[string]any{"active": nil}, map[string]any{"active": "false"},
		map[string]any{"name": "", "active": false}, map[string]any{"name": "Válida", "unknown": true}} {
		assertStatus(t, fixture.owner.request(t, http.MethodPatch, path, body), http.StatusBadRequest)
	}
	assertStatus(t, fixture.owner.request(t, http.MethodPatch, expenseCategoriesPath+"/rent", map[string]any{"active": false}), http.StatusBadRequest)
	for _, request := range []struct{ method, path string }{{http.MethodPost, expenseCategoriesPath}, {http.MethodPatch, path}} {
		withoutCSRF := fixture.start(t, t.Context(), map[string]any{"name": "Válida"})
		withoutCSRF.Method, withoutCSRF.URL.Path = request.method, request.path
		response, err := fixture.owner.client.Do(withoutCSRF)
		if err != nil {
			t.Fatal(err)
		}
		assertScheduleError(t, response, http.StatusForbidden, "csrf_failed")
	}
	addExpenseCategory(t, fixture.owner, strings.Repeat("á", 60))

	if _, err := integrationPool.Exec(t.Context(), "UPDATE establishment_trials SET starts_at = now() - interval '15 days', ends_at = now() - interval '1 day'"); err != nil {
		t.Fatal(err)
	}
	expired := readExpenseCategories(t, fixture.owner)
	if expired.CanWrite || len(expired.Categories) != 11 || expired.Categories[10] != (expenseCategoryBody{ID: category.ID, Kind: "custom", Name: "Uniformes", Active: true}) {
		t.Fatalf("unexpected read-only categories: %+v", expired)
	}
	assertScheduleError(t, fixture.owner.request(t, http.MethodPost, expenseCategoriesPath, map[string]any{"name": "Nova"}), http.StatusForbidden, "read_only")
	assertScheduleError(t, fixture.owner.request(t, http.MethodPatch, path, map[string]any{"active": false}), http.StatusForbidden, "read_only")
}
