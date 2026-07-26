package service

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/romanitalian/durapay/internal/domain"
	"github.com/romanitalian/durapay/internal/repo"
	"github.com/romanitalian/durapay/internal/telemetry"
	"github.com/romanitalian/durapay/internal/workflow"
)

type OrderService struct {
	repo    repo.OrderRepository
	starter workflow.Starter
	logger  *telemetry.Logger
}

func NewOrderService(orderRepo repo.OrderRepository, starter workflow.Starter, logger *telemetry.Logger) *OrderService {
	return &OrderService{repo: orderRepo, starter: starter, logger: logger}
}

func (s *OrderService) CreateOrder(ctx context.Context, rq domain.CreateOrderRQ) (domain.CreateOrderRS, error) {
	if rq.CustomerID == "" {
		return domain.CreateOrderRS{}, fmt.Errorf("customer_id required")
	}
	if rq.AmountCents <= 0 {
		return domain.CreateOrderRS{}, fmt.Errorf("amount_cents must be positive")
	}
	if rq.Email == "" {
		return domain.CreateOrderRS{}, fmt.Errorf("email required")
	}
	currency := rq.Currency
	if currency == "" {
		currency = "USD"
	}
	now := time.Now().UTC()
	order := domain.Order{
		ID:          uuid.NewString(),
		CustomerID:  rq.CustomerID,
		AmountCents: rq.AmountCents,
		Currency:    currency,
		Status:      domain.OrderStatusPending,
		Email:       rq.Email,
		Phone:       rq.Phone,
		DeviceToken: rq.DeviceToken,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.repo.Create(ctx, order); err != nil {
		return domain.CreateOrderRS{}, err
	}
	workflowID, err := s.starter.StartOrderPayment(ctx, order.ID)
	if err != nil {
		_ = s.repo.UpdateStatus(ctx, order.ID, domain.OrderStatusFailed)
		return domain.CreateOrderRS{}, err
	}
	_ = s.repo.UpdateWorkflowID(ctx, order.ID, workflowID)
	s.logger.Info("order created", map[string]any{"order_id": order.ID, "workflow_id": workflowID})
	return domain.CreateOrderRS{
		OrderID:    order.ID,
		WorkflowID: workflowID,
		Status:     domain.OrderStatusPending,
	}, nil
}

func (s *OrderService) GetOrder(ctx context.Context, id string) (domain.GetOrderRS, error) {
	order, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return domain.GetOrderRS{}, err
	}
	return domain.GetOrderRS{Order: order}, nil
}
