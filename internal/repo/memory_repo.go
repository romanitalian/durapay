package repo

import (
	"context"
	"sync"
	"time"

	"github.com/romanitalian/durapay/internal/domain"
)

type MemoryOrderRepository struct {
	mu            sync.RWMutex
	orders        map[string]domain.Order
	charges       map[string]domain.PaymentCharge
	notifications []domain.NotificationRecord
}

func NewMemoryOrderRepository() *MemoryOrderRepository {
	return &MemoryOrderRepository{
		orders:  map[string]domain.Order{},
		charges: map[string]domain.PaymentCharge{},
	}
}

func (r *MemoryOrderRepository) Create(_ context.Context, order domain.Order) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.orders[order.ID] = order
	return nil
}

func (r *MemoryOrderRepository) GetByID(_ context.Context, id string) (domain.Order, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	o, ok := r.orders[id]
	if !ok {
		return domain.Order{}, ErrNotFound
	}
	return o, nil
}

func (r *MemoryOrderRepository) UpdateStatus(_ context.Context, id, status string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	o, ok := r.orders[id]
	if !ok {
		return ErrNotFound
	}
	o.Status = status
	o.UpdatedAt = time.Now().UTC()
	r.orders[id] = o
	return nil
}

func (r *MemoryOrderRepository) UpdateWorkflowID(_ context.Context, id, workflowID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	o, ok := r.orders[id]
	if !ok {
		return ErrNotFound
	}
	o.WorkflowID = workflowID
	o.UpdatedAt = time.Now().UTC()
	r.orders[id] = o
	return nil
}

func (r *MemoryOrderRepository) UpdatePayment(_ context.Context, id, paymentID, status string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	o, ok := r.orders[id]
	if !ok {
		return ErrNotFound
	}
	o.PaymentID = paymentID
	o.Status = status
	o.UpdatedAt = time.Now().UTC()
	r.orders[id] = o
	return nil
}

func (r *MemoryOrderRepository) SaveCharge(_ context.Context, charge domain.PaymentCharge) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.charges[charge.IdempotencyKey]; ok {
		return nil
	}
	r.charges[charge.IdempotencyKey] = charge
	return nil
}

func (r *MemoryOrderRepository) GetCharge(_ context.Context, idempotencyKey string) (domain.PaymentCharge, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.charges[idempotencyKey]
	if !ok {
		return domain.PaymentCharge{}, ErrNotFound
	}
	return c, nil
}

func (r *MemoryOrderRepository) SaveNotification(_ context.Context, rec domain.NotificationRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.notifications = append(r.notifications, rec)
	return nil
}

func (r *MemoryOrderRepository) CountCharges(_ context.Context, orderID string) (int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	n := 0
	for _, c := range r.charges {
		if c.OrderID == orderID {
			n++
		}
	}
	return n, nil
}

func (r *MemoryOrderRepository) ListOrders(_ context.Context, filter domain.OrderListFilter) ([]domain.Order, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]domain.Order, 0, len(r.orders))
	for _, o := range r.orders {
		if filter.Status != "" && o.Status != filter.Status {
			continue
		}
		out = append(out, o)
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	if offset >= len(out) {
		return []domain.Order{}, nil
	}
	end := offset + limit
	if end > len(out) {
		end = len(out)
	}
	return out[offset:end], nil
}

func (r *MemoryOrderRepository) CountOrders(_ context.Context, status string) (int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if status == "" {
		return len(r.orders), nil
	}
	n := 0
	for _, o := range r.orders {
		if o.Status == status {
			n++
		}
	}
	return n, nil
}

func (r *MemoryOrderRepository) CountByStatus(_ context.Context) (map[string]int64, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := map[string]int64{}
	for _, o := range r.orders {
		out[o.Status]++
	}
	return out, nil
}

func (r *MemoryOrderRepository) ListChargesByOrderID(_ context.Context, orderID string) ([]domain.PaymentCharge, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]domain.PaymentCharge, 0)
	for _, c := range r.charges {
		if c.OrderID == orderID {
			out = append(out, c)
		}
	}
	return out, nil
}

func (r *MemoryOrderRepository) ListNotificationsByOrderID(_ context.Context, orderID string) ([]domain.NotificationRecord, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]domain.NotificationRecord, 0)
	for _, rec := range r.notifications {
		if rec.OrderID == orderID {
			out = append(out, rec)
		}
	}
	return out, nil
}

func (r *MemoryOrderRepository) Notifications() []domain.NotificationRecord {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]domain.NotificationRecord, len(r.notifications))
	copy(out, r.notifications)
	return out
}
