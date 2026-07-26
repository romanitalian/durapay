package workflow_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/romanitalian/durapay/internal/alert"
	"github.com/romanitalian/durapay/internal/circuitbreaker"
	"github.com/romanitalian/durapay/internal/domain"
	"github.com/romanitalian/durapay/internal/natsx"
	"github.com/romanitalian/durapay/internal/payment"
	"github.com/romanitalian/durapay/internal/repo"
	"github.com/romanitalian/durapay/internal/telemetry"
	"github.com/romanitalian/durapay/internal/workflow"
)

func TestOrderPaymentPipelineSuccess(t *testing.T) {
	ctx := context.Background()
	orderRepo := repo.NewMemoryOrderRepository()
	logger := telemetry.NewLogger("debug")
	pay := payment.NewMockProvider(orderRepo, circuitbreaker.New(3, time.Second))
	natsPub := natsx.NewMemoryPublisher()
	email := alert.NewLogEmail(logger)
	sms := alert.NewMemorySMS()
	push := alert.NewMemoryPush()
	fanout := alert.NewFanout(email, sms, push, orderRepo, logger)

	pipeline := workflow.NewOrderPaymentPipeline(workflow.Deps{
		Orders:   orderRepo,
		Payments: pay,
		NATS:     natsPub,
		Alerts:   fanout,
		Logger:   logger,
	})

	orderID := uuid.NewString()
	now := time.Now().UTC()
	err := orderRepo.Create(ctx, domain.Order{
		ID: orderID, CustomerID: "c1", AmountCents: 1500, Currency: "USD",
		Status: domain.OrderStatusPending, Email: "a@b.c", Phone: "+1000",
		DeviceToken: "dev-1", CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	res, err := pipeline.Run(ctx, workflow.OrderPaymentInput{OrderID: orderID})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if res.Status != domain.OrderStatusCompleted {
		t.Fatalf("status=%s", res.Status)
	}
	if pay.CallCount() != 1 {
		t.Fatalf("payment calls=%d", pay.CallCount())
	}
	if len(natsPub.Events) != 1 {
		t.Fatalf("nats events=%d", len(natsPub.Events))
	}
	got, err := orderRepo.GetByID(ctx, orderID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Status != domain.OrderStatusCompleted {
		t.Fatalf("order status=%s", got.Status)
	}
	if len(orderRepo.Notifications()) < 3 {
		t.Fatalf("notifications=%d", len(orderRepo.Notifications()))
	}
}

func TestPaymentIdempotency(t *testing.T) {
	ctx := context.Background()
	orderRepo := repo.NewMemoryOrderRepository()
	pay := payment.NewMockProvider(orderRepo, nil)
	orderID := uuid.NewString()
	_ = orderRepo.Create(ctx, domain.Order{
		ID: orderID, CustomerID: "c1", AmountCents: 100, Currency: "USD",
		Status: domain.OrderStatusPending, Email: "a@b.c",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	})
	rq := payment.ChargeRQ{OrderID: orderID, AmountCents: 100, IdempotencyKey: "pay:" + orderID}
	rs1, err := pay.Charge(ctx, rq)
	if err != nil {
		t.Fatalf("charge1: %v", err)
	}
	rs2, err := pay.Charge(ctx, rq)
	if err != nil {
		t.Fatalf("charge2: %v", err)
	}
	if rs1.PaymentID != rs2.PaymentID {
		t.Fatalf("expected same payment id")
	}
	if pay.CallCount() != 1 {
		t.Fatalf("expected single provider call, got %d", pay.CallCount())
	}
	n, err := orderRepo.CountCharges(ctx, orderID)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 1 {
		t.Fatalf("charges=%d", n)
	}
}
