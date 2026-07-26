package payment

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/romanitalian/durapay/internal/circuitbreaker"
	"github.com/romanitalian/durapay/internal/domain"
	"github.com/romanitalian/durapay/internal/repo"
	"github.com/romanitalian/durapay/internal/telemetry"
)

type ChargeRQ struct {
	OrderID       string
	AmountCents   int64
	IdempotencyKey string
}

type ChargeRS struct {
	PaymentID string
	Status    string
}

type Provider interface {
	Charge(ctx context.Context, rq ChargeRQ) (ChargeRS, error)
}

type MockProvider struct {
	repo      repo.OrderRepository
	breaker   *circuitbreaker.Breaker
	mu        sync.Mutex
	failNext  bool
	callCount int
}

func NewMockProvider(orderRepo repo.OrderRepository, breaker *circuitbreaker.Breaker) *MockProvider {
	return &MockProvider{repo: orderRepo, breaker: breaker}
}

func (p *MockProvider) SetFailNext(v bool) {
	p.mu.Lock()
	p.failNext = v
	p.mu.Unlock()
}

func (p *MockProvider) CallCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.callCount
}

func (p *MockProvider) Charge(ctx context.Context, rq ChargeRQ) (ChargeRS, error) {
	existing, err := p.repo.GetCharge(ctx, rq.IdempotencyKey)
	if err == nil {
		telemetry.PaymentCharges.WithLabelValues("idempotent_hit").Inc()
		return ChargeRS{PaymentID: existing.PaymentID, Status: existing.Status}, nil
	}
	if err != repo.ErrNotFound {
		return ChargeRS{}, err
	}

	if p.breaker != nil && !p.breaker.Allow() {
		telemetry.PaymentCharges.WithLabelValues("circuit_open").Inc()
		return ChargeRS{}, fmt.Errorf("payment circuit open")
	}

	p.mu.Lock()
	p.callCount++
	fail := p.failNext
	p.failNext = false
	p.mu.Unlock()

	if fail {
		if p.breaker != nil {
			p.breaker.Failure()
		}
		telemetry.PaymentCharges.WithLabelValues("failed").Inc()
		return ChargeRS{}, fmt.Errorf("mock payment failure")
	}

	paymentID := uuid.NewString()
	charge := domain.PaymentCharge{
		IdempotencyKey: rq.IdempotencyKey,
		OrderID:        rq.OrderID,
		PaymentID:      paymentID,
		AmountCents:    rq.AmountCents,
		Status:         "succeeded",
		CreatedAt:      time.Now().UTC(),
	}
	if err := p.repo.SaveCharge(ctx, charge); err != nil {
		if p.breaker != nil {
			p.breaker.Failure()
		}
		return ChargeRS{}, err
	}
	if p.breaker != nil {
		p.breaker.Success()
	}
	telemetry.PaymentCharges.WithLabelValues("succeeded").Inc()
	return ChargeRS{PaymentID: paymentID, Status: "succeeded"}, nil
}
