package service_test

import (
	"context"
	"testing"

	"github.com/romanitalian/durapay/internal/alert"
	"github.com/romanitalian/durapay/internal/circuitbreaker"
	"github.com/romanitalian/durapay/internal/domain"
	"github.com/romanitalian/durapay/internal/natsx"
	"github.com/romanitalian/durapay/internal/payment"
	"github.com/romanitalian/durapay/internal/repo"
	"github.com/romanitalian/durapay/internal/service"
	"github.com/romanitalian/durapay/internal/telemetry"
	"github.com/romanitalian/durapay/internal/workflow"
)

func TestCreateOrder(t *testing.T) {
	ctx := context.Background()
	orderRepo := repo.NewMemoryOrderRepository()
	logger := telemetry.NewLogger("info")
	pipeline := workflow.NewOrderPaymentPipeline(workflow.Deps{
		Orders:   orderRepo,
		Payments: payment.NewMockProvider(orderRepo, circuitbreaker.New(3, 0)),
		NATS:     natsx.NewMemoryPublisher(),
		Alerts:   alert.NewFanout(alert.NewLogEmail(logger), alert.NewMemorySMS(), alert.NewMemoryPush(), orderRepo, logger),
		Logger:   logger,
	})
	svc := service.NewOrderService(orderRepo, &workflow.SyncStarter{Pipeline: pipeline}, logger)
	rs, err := svc.CreateOrder(ctx, domain.CreateOrderRQ{
		CustomerID: "cust-1", AmountCents: 999, Email: "u@example.com", Phone: "+1", DeviceToken: "t",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if rs.OrderID == "" || rs.WorkflowID == "" {
		t.Fatalf("empty ids: %+v", rs)
	}
	got, err := svc.GetOrder(ctx, rs.OrderID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Order.Status != domain.OrderStatusCompleted {
		t.Fatalf("status=%s", got.Order.Status)
	}
}
