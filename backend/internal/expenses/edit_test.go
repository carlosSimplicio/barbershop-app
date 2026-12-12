package expenses

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestEditRulesDependOnTheStatusAndTheDay(t *testing.T) {
	today := time.Date(2027, time.January, 4, 0, 0, 0, 0, time.UTC)
	day := func(offset int) *time.Time { date := today.AddDate(0, 0, offset); return &date }
	amount := int64(500)
	earliest, mistyped := EarliestPaidExpenseDate, time.Date(26, time.December, 12, 0, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		name    string
		status  string
		planned *time.Time
		edit    expenseEdit
		want    error
	}{
		{"planned for today", statusPlanned, day(3), expenseEdit{PlannedDate: day(0)}, nil},
		{"planned for yesterday", statusPlanned, day(3), expenseEdit{PlannedDate: day(-1)}, errPastPlannedDate},
		{"overdue keeps its date", statusPlanned, day(-2), expenseEdit{PlannedDate: day(-2), AmountCents: &amount}, nil},
		{"overdue to another past date", statusPlanned, day(-2), expenseEdit{PlannedDate: day(-1)}, errPastPlannedDate},
		{"planned with a payment date", statusPlanned, day(0), expenseEdit{PaidDate: day(0)}, errUnexpectedPaidDate},
		{"paid with a past planned date", statusPaid, day(0), expenseEdit{PlannedDate: day(-30)}, nil},
		{"paid today", statusPaid, day(0), expenseEdit{PaidDate: day(0)}, nil},
		{"paid tomorrow", statusPaid, day(0), expenseEdit{PaidDate: day(1)}, errFuturePaidDate},
		{"paid on the earliest date", statusPaid, day(0), expenseEdit{PlannedDate: &earliest, PaidDate: &earliest}, nil},
		{"paid in a mistyped year", statusPaid, day(0), expenseEdit{PaidDate: &mistyped}, errEarlyPaidDate},
		{"paid with a mistyped planned year", statusPaid, day(0), expenseEdit{PlannedDate: &mistyped}, errEarlyPlannedDate},
		{"canceled", statusCanceled, day(0), expenseEdit{AmountCents: &amount}, errExpenseChanged},
	} {
		t.Run(test.name, func(t *testing.T) {
			current := expense{Status: test.status, PlannedDate: *test.planned}
			if test.status == statusPaid {
				current.PaidDate = day(-5)
			}
			next, err := test.edit.apply(current, today)
			if !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
			if err == nil && next.Status != test.status {
				t.Fatalf("edit changed the status to %s", next.Status)
			}
		})
	}
}

func TestExpenseValuesIgnoreWhatTheHistoryDoesNotRecord(t *testing.T) {
	paidDate := time.Date(2027, time.January, 4, 0, 0, 0, 0, time.UTC)
	samePaidDate := paidDate
	id := uuid.New()
	base := expense{Description: "Conta", Category: category{ID: id, Name: "Antes"}, AmountCents: 100, PlannedDate: paidDate, PaidDate: &paidDate, Status: statusPaid}
	renamed := base
	renamed.Category.Name, renamed.PaidDate = "Depois", &samePaidDate
	if !base.hasSameValues(renamed) {
		t.Fatal("a renamed category counted as a change")
	}
	for name, change := range map[string]func(*expense){
		"description":  func(item *expense) { item.Description = "Outra" },
		"category":     func(item *expense) { item.Category = category{DefaultCode: "rent"} },
		"amount":       func(item *expense) { item.AmountCents++ },
		"planned date": func(item *expense) { item.PlannedDate = paidDate.AddDate(0, 0, 1) },
		"paid date":    func(item *expense) { item.PaidDate = nil },
		"status":       func(item *expense) { item.Status = statusCanceled },
	} {
		other := base
		change(&other)
		if base.hasSameValues(other) || other.hasSameValues(base) {
			t.Errorf("a different %s was not noticed", name)
		}
	}
}
