package subscriptions

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
)

type ChargeKind string

const (
	ChargeInitial ChargeKind = "initial"
	ChargeRenewal ChargeKind = "renewal"
)

type ChargeDecision string

const (
	ChargeApproved ChargeDecision = "approved"
	ChargeRetry    ChargeDecision = "retry"
	ChargeDeclined ChargeDecision = "declined"
)

type ChargeRequest struct {
	OperationID uuid.UUID
	Kind        ChargeKind
	Attempt     int32
	AmountCents int64
	Currency    string
}

type BillingGateway interface {
	Charge(context.Context, ChargeRequest) (ChargeDecision, error)
}

type MockGateway struct {
	renewalScenario string
	logger          *slog.Logger
}

func NewMockGateway(renewalScenario string, logger *slog.Logger) *MockGateway {
	return &MockGateway{renewalScenario: renewalScenario, logger: logger}
}

func (gateway *MockGateway) Charge(ctx context.Context, input ChargeRequest) (ChargeDecision, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	decision := ChargeApproved
	if input.Kind == ChargeRenewal {
		switch gateway.renewalScenario {
		case "retry_once":
			if input.Attempt == 1 {
				decision = ChargeRetry
			}
		case "decline":
			decision = ChargeDeclined
		}
	}
	gateway.logger.InfoContext(ctx, "subscription_billing_decided", "provider", "mock", "kind", input.Kind, "decision", decision)
	return decision, nil
}
