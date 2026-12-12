package expenses

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func testDate(t *testing.T, value string) time.Time {
	t.Helper()
	date, err := time.Parse(time.DateOnly, value)
	if err != nil {
		t.Fatal(err)
	}
	return date
}

func assertFieldError(t *testing.T, err error, field string) {
	t.Helper()
	var refused *fieldError
	if field == "" {
		if err != nil {
			t.Errorf("unexpected refusal: %v", err)
		}
		return
	}
	if !errors.As(err, &refused) || refused.Field != field {
		t.Errorf("error = %v, want a refusal of %s", err, field)
	}
}

func TestNewExpenseDatesFollowTheStatus(t *testing.T) {
	for _, test := range []struct {
		name, status, planned, paid, refused string
	}{
		{"planned for today", statusPlanned, "2027-01-04", "", ""},
		{"planned for the future", statusPlanned, "2028-02-29", "", ""},
		{"planned for yesterday", statusPlanned, "2027-01-03", "", "planned_date"},
		{"paid today", statusPaid, "2027-01-04", "2027-01-04", ""},
		{"paid before an old planned date", statusPaid, "2020-01-01", "2019-12-31", ""},
		{"paid ahead of the planned date", statusPaid, "2027-03-01", "2027-01-04", ""},
		{"paid tomorrow", statusPaid, "2027-01-04", "2027-01-05", "paid_date"},
		{"paid on the earliest date", statusPaid, "2000-01-01", "2000-01-01", ""},
		{"paid before the earliest date", statusPaid, "2027-01-04", "1999-12-31", "paid_date"},
		{"paid with a mistyped planned year", statusPaid, "0026-12-12", "2027-01-04", "planned_date"},
	} {
		t.Run(test.name, func(t *testing.T) {
			values := expenseValues{Status: test.status, PlannedDate: testDate(t, test.planned)}
			if test.paid != "" {
				paid := testDate(t, test.paid)
				values.PaidDate = &paid
			}
			assertFieldError(t, validateNewDates(values, testDate(t, "2027-01-04")), test.refused)
		})
	}
}

func TestCivilTodayChangesAtLocalMidnight(t *testing.T) {
	for zone, midnight := range map[string]string{
		"America/Noronha": "2027-01-04T02:00:00Z", "America/Sao_Paulo": "2027-01-04T03:00:00Z",
		"America/Manaus": "2027-01-04T04:00:00Z", "America/Rio_Branco": "2027-01-04T05:00:00Z",
	} {
		location, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		at, err := time.Parse(time.RFC3339, midnight)
		if err != nil {
			t.Fatal(err)
		}
		if before, after := civilToday(at.Add(-time.Second), location), civilToday(at, location); !before.Equal(testDate(t, "2027-01-03")) || !after.Equal(testDate(t, "2027-01-04")) {
			t.Errorf("%s: before = %v, after = %v", zone, before, after)
		}
	}
}

func TestNormalizeExpenseValuesEnforcesLimits(t *testing.T) {
	paid := testDate(t, "2027-01-04")
	valid := expenseValues{Description: " Conta de luz ", AmountCents: 1, Status: statusPlanned}
	normalized, err := normalizeValues(valid)
	if err != nil || normalized.Description != "Conta de luz" {
		t.Fatalf("values = %+v, error = %v", normalized, err)
	}
	for _, test := range []struct {
		name, refused string
		change        func(*expenseValues)
	}{
		{"largest values", "", func(values *expenseValues) {
			values.Description, values.AmountCents = strings.Repeat("á", MaxDescriptionCodePoints), MaxAmountCents
		}},
		{"empty description", "description", func(values *expenseValues) { values.Description = " " }},
		{"long description", "description", func(values *expenseValues) { values.Description = strings.Repeat("á", MaxDescriptionCodePoints+1) }},
		{"zero amount", "amount_cents", func(values *expenseValues) { values.AmountCents = 0 }},
		{"amount above the limit", "amount_cents", func(values *expenseValues) { values.AmountCents = MaxAmountCents + 1 }},
		{"canceled", "status", func(values *expenseValues) { values.Status = statusCanceled }},
		{"paid without date", "paid_date", func(values *expenseValues) { values.Status = statusPaid }},
		{"planned with payment date", "paid_date", func(values *expenseValues) { values.PaidDate = &paid }},
	} {
		t.Run(test.name, func(t *testing.T) {
			values := valid
			test.change(&values)
			_, err := normalizeValues(values)
			assertFieldError(t, err, test.refused)
		})
	}
}
