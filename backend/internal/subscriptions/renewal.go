package subscriptions

import (
	"context"
	"log/slog"
	"time"
)

const (
	renewalBatchSize    = 20
	renewalPollInterval = 5 * time.Second
	initialRetryDelay   = time.Minute
	maximumRetryDelay   = time.Hour
)

type RenewalBatch struct {
	Approved, Retried, Declined int
	MaximumDelay                time.Duration
}

type RenewalService struct {
	store   *PostgresStore
	billing BillingGateway
	now     func() time.Time
}

func NewRenewalService(store *PostgresStore, billing BillingGateway, now func() time.Time) *RenewalService {
	return &RenewalService{store: store, billing: billing, now: now}
}

func (service *RenewalService) ProcessDue(ctx context.Context) (RenewalBatch, error) {
	var batch RenewalBatch
	if service.billing == nil {
		return batch, errBillingUnavailable
	}
	for range renewalBatchSize {
		decision, delay, err := service.store.processRenewal(ctx, service.now, service.charge)
		if err != nil || decision == "" {
			return batch, err
		}
		batch.MaximumDelay = max(batch.MaximumDelay, delay)
		switch decision {
		case ChargeApproved:
			batch.Approved++
		case ChargeRetry:
			batch.Retried++
		case ChargeDeclined:
			batch.Declined++
		}
	}
	return batch, nil
}

func (service *RenewalService) charge(ctx context.Context, request ChargeRequest) ChargeDecision {
	decision, err := service.billing.Charge(ctx, request)
	if err == nil && (decision == ChargeApproved || decision == ChargeDeclined) {
		return decision
	}
	return ChargeRetry
}

func (service *RenewalService) Run(ctx context.Context, logger *slog.Logger) {
	logger.Info("subscription_renewal_started")
	defer logger.Info("subscription_renewal_stopped")
	ticker := time.NewTicker(renewalPollInterval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		batch, err := service.ProcessDue(ctx)
		if batch.Approved+batch.Retried+batch.Declined > 0 {
			logger.Info("subscription_renewal_batch", "approved", batch.Approved, "retried", batch.Retried,
				"declined", batch.Declined, "maximum_delay_ms", batch.MaximumDelay.Milliseconds())
		}
		if err != nil && ctx.Err() == nil {
			logger.Error("subscription_renewal_batch_failed")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func retryDelay(attempt int32) time.Duration {
	// Cap the shift before multiplying so a long outage cannot overflow the duration.
	steps := min(max(attempt-firstChargeAttempt, 0), 6)
	return min(initialRetryDelay<<steps, maximumRetryDelay)
}
