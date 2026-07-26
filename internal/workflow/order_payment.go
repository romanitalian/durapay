package workflow

import (
	"context"
	"fmt"
	"strings"

	"github.com/romanitalian/durapay/internal/alert"
	"github.com/romanitalian/durapay/internal/domain"
	"github.com/romanitalian/durapay/internal/natsx"
	"github.com/romanitalian/durapay/internal/payment"
	"github.com/romanitalian/durapay/internal/repo"
	"github.com/romanitalian/durapay/internal/telemetry"
)

const (
	WorkflowNameOrderPayment = "OrderPayment"
	QueuePayments            = "payments"
	QueueNotifications       = "notifications"
	AppVersion               = "durapay-v1"
)

type OrderPaymentInput struct {
	OrderID string
}

type OrderPaymentResult struct {
	OrderID   string
	PaymentID string
	Status    string
}

type Deps struct {
	Orders   repo.OrderRepository
	Payments payment.Provider
	NATS     natsx.Publisher
	Alerts   alert.Notifier
	Logger   *telemetry.Logger
}

type OrderPaymentPipeline struct {
	deps Deps
}

func NewOrderPaymentPipeline(deps Deps) *OrderPaymentPipeline {
	return &OrderPaymentPipeline{deps: deps}
}

func (p *OrderPaymentPipeline) Run(ctx context.Context, in OrderPaymentInput) (OrderPaymentResult, error) {
	order, err := p.validateOrder(ctx, in.OrderID)
	if err != nil {
		telemetry.WorkflowRuns.WithLabelValues(WorkflowNameOrderPayment, "validate_failed").Inc()
		return OrderPaymentResult{}, err
	}
	if err := p.reserveInventory(ctx, order.ID); err != nil {
		telemetry.WorkflowRuns.WithLabelValues(WorkflowNameOrderPayment, "reserve_failed").Inc()
		_ = p.deps.Orders.UpdateStatus(ctx, order.ID, domain.OrderStatusFailed)
		return OrderPaymentResult{}, err
	}
	chargeRS, err := p.chargePayment(ctx, order)
	if err != nil {
		telemetry.WorkflowRuns.WithLabelValues(WorkflowNameOrderPayment, "charge_failed").Inc()
		_ = p.deps.Orders.UpdateStatus(ctx, order.ID, domain.OrderStatusFailed)
		return OrderPaymentResult{}, err
	}
	if err := p.markPaid(ctx, order.ID, chargeRS.PaymentID); err != nil {
		telemetry.WorkflowRuns.WithLabelValues(WorkflowNameOrderPayment, "mark_paid_failed").Inc()
		return OrderPaymentResult{}, err
	}
	if err := p.publishPaid(ctx, order.ID, chargeRS.PaymentID); err != nil {
		telemetry.WorkflowRuns.WithLabelValues(WorkflowNameOrderPayment, "publish_failed").Inc()
		return OrderPaymentResult{}, err
	}
	if err := p.notify(ctx, order); err != nil {
		telemetry.WorkflowRuns.WithLabelValues(WorkflowNameOrderPayment, "notify_failed").Inc()
		return OrderPaymentResult{}, err
	}
	if err := p.deps.Orders.UpdateStatus(ctx, order.ID, domain.OrderStatusCompleted); err != nil {
		return OrderPaymentResult{}, err
	}
	telemetry.WorkflowRuns.WithLabelValues(WorkflowNameOrderPayment, "success").Inc()
	return OrderPaymentResult{
		OrderID:   order.ID,
		PaymentID: chargeRS.PaymentID,
		Status:    domain.OrderStatusCompleted,
	}, nil
}

func (p *OrderPaymentPipeline) validateOrder(ctx context.Context, orderID string) (domain.Order, error) {
	order, err := p.deps.Orders.GetByID(ctx, orderID)
	if err != nil {
		return domain.Order{}, err
	}
	if order.AmountCents <= 0 {
		return domain.Order{}, fmt.Errorf("invalid amount")
	}
	if order.Email == "" {
		return domain.Order{}, fmt.Errorf("email required")
	}
	p.deps.Logger.Info("validated order", map[string]any{"order_id": orderID})
	return order, nil
}

func (p *OrderPaymentPipeline) reserveInventory(ctx context.Context, orderID string) error {
	if err := p.deps.Orders.UpdateStatus(ctx, orderID, domain.OrderStatusReserved); err != nil {
		return err
	}
	p.deps.Logger.Info("inventory reserved", map[string]any{"order_id": orderID})
	return nil
}

func (p *OrderPaymentPipeline) chargePayment(ctx context.Context, order domain.Order) (payment.ChargeRS, error) {
	var key strings.Builder
	key.WriteString("pay:")
	key.WriteString(order.ID)
	return p.deps.Payments.Charge(ctx, payment.ChargeRQ{
		OrderID:        order.ID,
		AmountCents:    order.AmountCents,
		IdempotencyKey: key.String(),
	})
}

func (p *OrderPaymentPipeline) markPaid(ctx context.Context, orderID, paymentID string) error {
	return p.deps.Orders.UpdatePayment(ctx, orderID, paymentID, domain.OrderStatusPaid)
}

func (p *OrderPaymentPipeline) publishPaid(ctx context.Context, orderID, paymentID string) error {
	return p.deps.NATS.PublishOrderPaid(ctx, natsx.OrderPaidEvent{
		OrderID:   orderID,
		PaymentID: paymentID,
		Status:    domain.OrderStatusPaid,
	})
}

func (p *OrderPaymentPipeline) notify(ctx context.Context, order domain.Order) error {
	if err := p.deps.Orders.UpdateStatus(ctx, order.ID, domain.OrderStatusNotifying); err != nil {
		return err
	}
	var msg strings.Builder
	msg.WriteString("Order ")
	msg.WriteString(order.ID)
	msg.WriteString(" paid successfully")
	return p.deps.Alerts.NotifyAll(ctx, alert.NotifyRQ{
		OrderID:     order.ID,
		Email:       order.Email,
		Phone:       order.Phone,
		DeviceToken: order.DeviceToken,
		Message:     msg.String(),
	})
}
