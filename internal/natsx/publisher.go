package natsx

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/nats-io/nats.go"
	"github.com/romanitalian/durapay/internal/telemetry"
)

const SubjectOrderPaid = "orders.paid"

type OrderPaidEvent struct {
	OrderID   string `json:"order_id"`
	PaymentID string `json:"payment_id"`
	Status    string `json:"status"`
}

type Publisher interface {
	PublishOrderPaid(ctx context.Context, ev OrderPaidEvent) error
	Close()
}

type NATSPublisher struct {
	nc     *nats.Conn
	logger *telemetry.Logger
}

func Connect(url string, logger *telemetry.Logger) (*NATSPublisher, error) {
	nc, err := nats.Connect(url)
	if err != nil {
		return nil, fmt.Errorf("nats connect: %v", err)
	}
	return &NATSPublisher{nc: nc, logger: logger}, nil
}

func (p *NATSPublisher) PublishOrderPaid(_ context.Context, ev OrderPaidEvent) error {
	b, err := json.Marshal(ev)
	if err != nil {
		return fmt.Errorf("marshal order paid: %v", err)
	}
	if err := p.nc.Publish(SubjectOrderPaid, b); err != nil {
		return fmt.Errorf("publish order paid: %v", err)
	}
	p.logger.Info("published order paid", map[string]any{"order_id": ev.OrderID, "subject": SubjectOrderPaid})
	return nil
}

func (p *NATSPublisher) Close() {
	if p.nc != nil {
		p.nc.Close()
	}
}

type MemoryPublisher struct {
	Events []OrderPaidEvent
}

func NewMemoryPublisher() *MemoryPublisher {
	return &MemoryPublisher{}
}

func (p *MemoryPublisher) PublishOrderPaid(_ context.Context, ev OrderPaidEvent) error {
	p.Events = append(p.Events, ev)
	return nil
}

func (p *MemoryPublisher) Close() {}
