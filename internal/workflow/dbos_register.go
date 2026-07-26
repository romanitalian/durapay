package workflow

import (
	"context"
	"fmt"
	"sync"

	"github.com/dbos-inc/dbos-transact-golang/dbos"
	"github.com/romanitalian/durapay/internal/domain"
	"github.com/romanitalian/durapay/internal/telemetry"
)

var (
	pipelineMu sync.RWMutex
	pipeline   *OrderPaymentPipeline
)

func SetPipeline(p *OrderPaymentPipeline) {
	pipelineMu.Lock()
	pipeline = p
	pipelineMu.Unlock()
}

func getPipeline() *OrderPaymentPipeline {
	pipelineMu.RLock()
	defer pipelineMu.RUnlock()
	return pipeline
}

// OrderPaymentWorkflow is the durable DBOS workflow entrypoint.
func OrderPaymentWorkflow(dbosCtx dbos.DBOSContext, in OrderPaymentInput) (OrderPaymentResult, error) {
	p := getPipeline()
	if p == nil {
		return OrderPaymentResult{}, fmt.Errorf("workflow pipeline is not configured")
	}
	return runDurable(dbosCtx, p, in)
}

// Register binds durable DBOS workflows and queues for the worker process.
func Register(ctx dbos.DBOSContext, p *OrderPaymentPipeline, logger *telemetry.Logger) error {
	SetPipeline(p)
	dbos.RegisterWorkflow(ctx, OrderPaymentWorkflow, dbos.WithWorkflowName(WorkflowNameOrderPayment))

	if _, err := dbos.RegisterQueue(ctx, QueuePayments); err != nil {
		return fmt.Errorf("register payments queue: %v", err)
	}
	if _, err := dbos.RegisterQueue(ctx, QueueNotifications); err != nil {
		return fmt.Errorf("register notifications queue: %v", err)
	}
	logger.Info("dbos workflows registered", map[string]any{
		"workflow": WorkflowNameOrderPayment,
		"queues":   []string{QueuePayments, QueueNotifications},
	})
	return nil
}

func runDurable(dbosCtx dbos.DBOSContext, p *OrderPaymentPipeline, in OrderPaymentInput) (OrderPaymentResult, error) {
	base := context.Background()

	_, err := dbos.RunAsStep(dbosCtx, func(_ context.Context) (string, error) {
		_, e := p.validateOrder(base, in.OrderID)
		if e != nil {
			return "", e
		}
		return "ok", nil
	}, dbos.WithStepName("ValidateOrder"))
	if err != nil {
		return OrderPaymentResult{}, err
	}

	_, err = dbos.RunAsStep(dbosCtx, func(_ context.Context) (string, error) {
		return "ok", p.reserveInventory(base, in.OrderID)
	}, dbos.WithStepName("ReserveInventory"))
	if err != nil {
		_ = p.deps.Orders.UpdateStatus(base, in.OrderID, domain.OrderStatusFailed)
		return OrderPaymentResult{}, err
	}

	paymentID, err := dbos.RunAsStep(dbosCtx, func(_ context.Context) (string, error) {
		o, e := p.deps.Orders.GetByID(base, in.OrderID)
		if e != nil {
			return "", e
		}
		rs, e := p.chargePayment(base, o)
		if e != nil {
			return "", e
		}
		return rs.PaymentID, nil
	}, dbos.WithStepName("ChargePayment"))
	if err != nil {
		_ = p.deps.Orders.UpdateStatus(base, in.OrderID, domain.OrderStatusFailed)
		return OrderPaymentResult{}, err
	}

	_, err = dbos.RunAsStep(dbosCtx, func(_ context.Context) (string, error) {
		return "ok", p.markPaid(base, in.OrderID, paymentID)
	}, dbos.WithStepName("MarkOrderPaid"))
	if err != nil {
		return OrderPaymentResult{}, err
	}

	_, err = dbos.RunAsStep(dbosCtx, func(_ context.Context) (string, error) {
		return "ok", p.publishPaid(base, in.OrderID, paymentID)
	}, dbos.WithStepName("PublishNATS"))
	if err != nil {
		return OrderPaymentResult{}, err
	}

	_, err = dbos.RunAsStep(dbosCtx, func(_ context.Context) (string, error) {
		o, e := p.deps.Orders.GetByID(base, in.OrderID)
		if e != nil {
			return "", e
		}
		return "ok", p.notify(base, o)
	}, dbos.WithStepName("NotifyFanout"))
	if err != nil {
		return OrderPaymentResult{}, err
	}

	_, err = dbos.RunAsStep(dbosCtx, func(_ context.Context) (string, error) {
		return "ok", p.deps.Orders.UpdateStatus(base, in.OrderID, domain.OrderStatusCompleted)
	}, dbos.WithStepName("CompleteOrder"))
	if err != nil {
		return OrderPaymentResult{}, err
	}

	telemetry.WorkflowRuns.WithLabelValues(WorkflowNameOrderPayment, "success").Inc()
	return OrderPaymentResult{
		OrderID:   in.OrderID,
		PaymentID: paymentID,
		Status:    domain.OrderStatusCompleted,
	}, nil
}

// Starter starts workflows from the API process.
type Starter interface {
	StartOrderPayment(ctx context.Context, orderID string) (workflowID string, err error)
}

type SyncStarter struct {
	Pipeline *OrderPaymentPipeline
}

func (s *SyncStarter) StartOrderPayment(ctx context.Context, orderID string) (string, error) {
	res, err := s.Pipeline.Run(ctx, OrderPaymentInput{OrderID: orderID})
	if err != nil {
		return "", err
	}
	return res.OrderID, nil
}

type ClientStarter struct {
	Client dbos.Client
}

func (s *ClientStarter) StartOrderPayment(_ context.Context, orderID string) (string, error) {
	handle, err := dbos.Enqueue[OrderPaymentInput, OrderPaymentResult](
		s.Client,
		QueuePayments,
		WorkflowNameOrderPayment,
		OrderPaymentInput{OrderID: orderID},
		dbos.WithEnqueueApplicationVersion(AppVersion),
	)
	if err != nil {
		return "", fmt.Errorf("enqueue workflow: %v", err)
	}
	return handle.GetWorkflowID(), nil
}
