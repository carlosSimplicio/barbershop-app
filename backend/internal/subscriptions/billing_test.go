package subscriptions

import (
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"
)

func TestMockBillingSimulatesIdenticalAttemptsDeterministically(t *testing.T) {
	for _, test := range []struct {
		name, scenario string
		kind           ChargeKind
		attempt        int32
		expected       ChargeDecision
	}{
		{"checkout", "decline", ChargeInitial, 1, ChargeApproved},
		{"renewal", "approve", ChargeRenewal, 1, ChargeApproved},
		{"first renewal attempt", "retry_once", ChargeRenewal, 1, ChargeRetry},
		{"next renewal attempt", "retry_once", ChargeRenewal, 2, ChargeApproved},
		{"definitive refusal", "decline", ChargeRenewal, 1, ChargeDeclined},
	} {
		t.Run(test.name, func(t *testing.T) {
			gateway := NewMockGateway(test.scenario, slog.New(slog.NewTextHandler(io.Discard, nil)))
			input := ChargeRequest{OperationID: uuid.New(), Kind: test.kind, Attempt: test.attempt, AmountCents: 2000, Currency: "BRL"}
			for range 2 {
				decision, err := gateway.Charge(t.Context(), input)
				if err != nil || decision != test.expected {
					t.Fatalf("decision = %q, err = %v, want %q", decision, err, test.expected)
				}
			}
		})
	}
}
