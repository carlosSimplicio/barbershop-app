//go:build integration

package integration_test

import (
	"net/http"
	"reflect"
	"strconv"
	"testing"
	"time"
)

func TestHistoryListsReceiptCorrectionsAndVoidsInOrder(t *testing.T) {
	fixture, completedAt := newCompletedFixture(t, commissionBody("percentage", "rate_basis_points", 1000))
	professional := agendaProfessional(t, fixture.owner, "pro@"+fixture.pair.slug+".example.test")
	createServicesProfessional(t, fixture.owner, "Outra profissional", "outra-recibo@example.test")
	other := agendaProfessional(t, fixture.owner, "outra-recibo@example.test")
	step := func(minutes int) { fixture.clock.Store(completedAt.Add(time.Duration(minutes) * time.Minute).Unix()) }
	step(1)
	readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, completionCorrectionPath(fixture.appointmentID), completionCorrectionInput("1", 0, "")))
	step(2)
	readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, completionCorrectionPath(fixture.appointmentID), completionCorrectionInput("2", 500, "cash")))
	step(3)
	readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, operationalCorrectionPath(fixture.appointmentID), correctionInput("3", "no_show")))
	step(4)
	readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, operationalCorrectionPath(fixture.appointmentID), completedCorrectionInput("4", "card")))
	step(5)
	readAgendaStateUpdate(t, fixture.owner.request(t, http.MethodPost, completionVoidPath(fixture.appointmentID), completionVoidInput("5")))

	path := operationalBookingPath + "/" + fixture.appointmentID.String() + "/history"
	receipt := func(charged, commission float64, method string) map[string]any {
		value := map[string]any{"charged_amount_cents": charged, "commission_amount_cents": commission}
		if method != "" {
			value["payment_method"] = method
		}
		return value
	}
	const stateReason = "Estado conferido pelo proprietário"
	expected := []map[string]any{
		{"kind": "receipt_void", "minute": 5, "reason": "Lançado por engano", "receipt": receipt(1000, 100, "card")},
		{"kind": "state_change", "minute": 4, "reason": stateReason, "previous_state": "no_show", "new_state": "completed"},
		{"kind": "state_change", "minute": 3, "reason": stateReason, "previous_state": "completed", "new_state": "no_show"},
		{"kind": "receipt_void", "minute": 3, "reason": stateReason, "receipt": receipt(500, 50, "cash")},
		{"kind": "receipt_correction", "minute": 2, "reason": completionCorrectionReason, "before": receipt(0, 0, ""), "after": receipt(500, 50, "cash")},
		{"kind": "receipt_correction", "minute": 1, "reason": completionCorrectionReason, "before": receipt(1000, 100, "pix"), "after": receipt(0, 0, "")},
		{"kind": "state_change", "minute": 0, "previous_state": "scheduled", "new_state": "completed"},
	}
	for _, client := range []*testApplication{fixture.owner, professional} {
		for offset, want := range expected {
			page := readOperationalHistory(t, client, path+"?limit=1&offset="+strconv.Itoa(offset))
			items := page["items"].([]any)
			if len(items) != 1 || page["has_more"] != (offset < len(expected)-1) {
				t.Fatalf("unexpected page at %d: %+v", offset, page)
			}
			got := items[0].(map[string]any)
			at := completedAt.Add(time.Duration(want["minute"].(int)) * time.Minute).UTC().Format(time.RFC3339)
			if got["id"] == "" || got["changed_at"] != at || !reflect.DeepEqual(got["actor"], map[string]any{"source": "staff", "role": "owner"}) {
				t.Fatalf("unexpected entry at %d: %+v", offset, got)
			}
			delete(got, "id")
			delete(got, "changed_at")
			delete(got, "actor")
			comparable := map[string]any{}
			for key, value := range want {
				if key != "minute" {
					comparable[key] = value
				}
			}
			if !reflect.DeepEqual(got, comparable) {
				t.Fatalf("entry at %d = %+v, want %+v", offset, got, comparable)
			}
		}
	}
	assertScheduleError(t, other.request(t, http.MethodGet, path, nil), http.StatusNotFound, "appointment_not_found")
}
