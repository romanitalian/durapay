package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/romanitalian/durapay/internal/domain"
)

var ErrNotFound = errors.New("not found")

type OrderRepository interface {
	Create(ctx context.Context, order domain.Order) error
	GetByID(ctx context.Context, id string) (domain.Order, error)
	UpdateStatus(ctx context.Context, id, status string) error
	UpdateWorkflowID(ctx context.Context, id, workflowID string) error
	UpdatePayment(ctx context.Context, id, paymentID, status string) error
	SaveCharge(ctx context.Context, charge domain.PaymentCharge) error
	GetCharge(ctx context.Context, idempotencyKey string) (domain.PaymentCharge, error)
	SaveNotification(ctx context.Context, rec domain.NotificationRecord) error
	CountCharges(ctx context.Context, orderID string) (int, error)
	ListOrders(ctx context.Context, filter domain.OrderListFilter) ([]domain.Order, error)
	CountOrders(ctx context.Context, status string) (int, error)
	CountByStatus(ctx context.Context) (map[string]int64, error)
	ListChargesByOrderID(ctx context.Context, orderID string) ([]domain.PaymentCharge, error)
	ListNotificationsByOrderID(ctx context.Context, orderID string) ([]domain.NotificationRecord, error)
}

type PostgresOrderRepository struct {
	db *sql.DB
}

func NewPostgresOrderRepository(db *sql.DB) *PostgresOrderRepository {
	return &PostgresOrderRepository{db: db}
}

func (r *PostgresOrderRepository) Create(ctx context.Context, order domain.Order) error {
	const q = `
INSERT INTO orders (
  id, customer_id, amount_cents, currency, status, email, phone, device_token, workflow_id, payment_id, created_at, updated_at
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`
	_, err := r.db.ExecContext(ctx, q,
		order.ID, order.CustomerID, order.AmountCents, order.Currency, order.Status,
		order.Email, order.Phone, order.DeviceToken, order.WorkflowID, order.PaymentID,
		order.CreatedAt, order.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("create order: %v", err)
	}
	return nil
}

func (r *PostgresOrderRepository) GetByID(ctx context.Context, id string) (domain.Order, error) {
	const q = `
SELECT id, customer_id, amount_cents, currency, status, email, phone, device_token, workflow_id, payment_id, created_at, updated_at
FROM orders WHERE id = $1`
	var o domain.Order
	err := r.db.QueryRowContext(ctx, q, id).Scan(
		&o.ID, &o.CustomerID, &o.AmountCents, &o.Currency, &o.Status,
		&o.Email, &o.Phone, &o.DeviceToken, &o.WorkflowID, &o.PaymentID,
		&o.CreatedAt, &o.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Order{}, ErrNotFound
	}
	if err != nil {
		return domain.Order{}, fmt.Errorf("get order: %v", err)
	}
	return o, nil
}

func (r *PostgresOrderRepository) UpdateStatus(ctx context.Context, id, status string) error {
	const q = `UPDATE orders SET status = $2, updated_at = $3 WHERE id = $1`
	res, err := r.db.ExecContext(ctx, q, id, status, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("update status: %v", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("update status rows: %v", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *PostgresOrderRepository) UpdateWorkflowID(ctx context.Context, id, workflowID string) error {
	const q = `UPDATE orders SET workflow_id = $2, updated_at = $3 WHERE id = $1`
	_, err := r.db.ExecContext(ctx, q, id, workflowID, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("update workflow id: %v", err)
	}
	return nil
}

func (r *PostgresOrderRepository) UpdatePayment(ctx context.Context, id, paymentID, status string) error {
	const q = `UPDATE orders SET payment_id = $2, status = $3, updated_at = $4 WHERE id = $1`
	_, err := r.db.ExecContext(ctx, q, id, paymentID, status, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("update payment: %v", err)
	}
	return nil
}

func (r *PostgresOrderRepository) SaveCharge(ctx context.Context, charge domain.PaymentCharge) error {
	const q = `
INSERT INTO payment_charges (idempotency_key, order_id, payment_id, amount_cents, status, created_at)
VALUES ($1,$2,$3,$4,$5,$6)
ON CONFLICT (idempotency_key) DO NOTHING`
	_, err := r.db.ExecContext(ctx, q,
		charge.IdempotencyKey, charge.OrderID, charge.PaymentID, charge.AmountCents, charge.Status, charge.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("save charge: %v", err)
	}
	return nil
}

func (r *PostgresOrderRepository) GetCharge(ctx context.Context, idempotencyKey string) (domain.PaymentCharge, error) {
	const q = `
SELECT idempotency_key, order_id, payment_id, amount_cents, status, created_at
FROM payment_charges WHERE idempotency_key = $1`
	var c domain.PaymentCharge
	err := r.db.QueryRowContext(ctx, q, idempotencyKey).Scan(
		&c.IdempotencyKey, &c.OrderID, &c.PaymentID, &c.AmountCents, &c.Status, &c.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.PaymentCharge{}, ErrNotFound
	}
	if err != nil {
		return domain.PaymentCharge{}, fmt.Errorf("get charge: %v", err)
	}
	return c, nil
}

func (r *PostgresOrderRepository) SaveNotification(ctx context.Context, rec domain.NotificationRecord) error {
	const q = `
INSERT INTO notification_log (order_id, channel, destination, status, created_at)
VALUES ($1,$2,$3,$4,$5)`
	_, err := r.db.ExecContext(ctx, q, rec.OrderID, rec.Channel, rec.Destination, rec.Status, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("save notification: %v", err)
	}
	return nil
}

func (r *PostgresOrderRepository) CountCharges(ctx context.Context, orderID string) (int, error) {
	const q = `SELECT COUNT(1) FROM payment_charges WHERE order_id = $1`
	var n int
	err := r.db.QueryRowContext(ctx, q, orderID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count charges: %v", err)
	}
	return n, nil
}

func (r *PostgresOrderRepository) ListOrders(ctx context.Context, filter domain.OrderListFilter) ([]domain.Order, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	var rows *sql.Rows
	var err error
	if filter.Status != "" {
		const q = `
SELECT id, customer_id, amount_cents, currency, status, email, phone, device_token, workflow_id, payment_id, created_at, updated_at
FROM orders WHERE status = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3`
		rows, err = r.db.QueryContext(ctx, q, filter.Status, limit, offset)
	} else {
		const q = `
SELECT id, customer_id, amount_cents, currency, status, email, phone, device_token, workflow_id, payment_id, created_at, updated_at
FROM orders
ORDER BY created_at DESC
LIMIT $1 OFFSET $2`
		rows, err = r.db.QueryContext(ctx, q, limit, offset)
	}
	if err != nil {
		return nil, fmt.Errorf("list orders: %v", err)
	}
	defer rows.Close()
	out := make([]domain.Order, 0)
	for rows.Next() {
		var o domain.Order
		if scanErr := rows.Scan(
			&o.ID, &o.CustomerID, &o.AmountCents, &o.Currency, &o.Status,
			&o.Email, &o.Phone, &o.DeviceToken, &o.WorkflowID, &o.PaymentID,
			&o.CreatedAt, &o.UpdatedAt,
		); scanErr != nil {
			return nil, fmt.Errorf("list orders scan: %v", scanErr)
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list orders rows: %v", err)
	}
	return out, nil
}

func (r *PostgresOrderRepository) CountOrders(ctx context.Context, status string) (int, error) {
	var n int
	var err error
	if status != "" {
		err = r.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM orders WHERE status = $1`, status).Scan(&n)
	} else {
		err = r.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM orders`).Scan(&n)
	}
	if err != nil {
		return 0, fmt.Errorf("count orders: %v", err)
	}
	return n, nil
}

func (r *PostgresOrderRepository) CountByStatus(ctx context.Context) (map[string]int64, error) {
	const q = `SELECT status, COUNT(1) FROM orders GROUP BY status`
	rows, err := r.db.QueryContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("count by status: %v", err)
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var status string
		var n int64
		if scanErr := rows.Scan(&status, &n); scanErr != nil {
			return nil, fmt.Errorf("count by status scan: %v", scanErr)
		}
		out[status] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("count by status rows: %v", err)
	}
	return out, nil
}

func (r *PostgresOrderRepository) ListChargesByOrderID(ctx context.Context, orderID string) ([]domain.PaymentCharge, error) {
	const q = `
SELECT idempotency_key, order_id, payment_id, amount_cents, status, created_at
FROM payment_charges WHERE order_id = $1
ORDER BY created_at DESC`
	rows, err := r.db.QueryContext(ctx, q, orderID)
	if err != nil {
		return nil, fmt.Errorf("list charges: %v", err)
	}
	defer rows.Close()
	out := make([]domain.PaymentCharge, 0)
	for rows.Next() {
		var c domain.PaymentCharge
		if scanErr := rows.Scan(&c.IdempotencyKey, &c.OrderID, &c.PaymentID, &c.AmountCents, &c.Status, &c.CreatedAt); scanErr != nil {
			return nil, fmt.Errorf("list charges scan: %v", scanErr)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list charges rows: %v", err)
	}
	return out, nil
}

func (r *PostgresOrderRepository) ListNotificationsByOrderID(ctx context.Context, orderID string) ([]domain.NotificationRecord, error) {
	const q = `
SELECT id, order_id, channel, destination, status, created_at
FROM notification_log WHERE order_id = $1
ORDER BY created_at DESC`
	rows, err := r.db.QueryContext(ctx, q, orderID)
	if err != nil {
		return nil, fmt.Errorf("list notifications: %v", err)
	}
	defer rows.Close()
	out := make([]domain.NotificationRecord, 0)
	for rows.Next() {
		var rec domain.NotificationRecord
		if scanErr := rows.Scan(&rec.ID, &rec.OrderID, &rec.Channel, &rec.Destination, &rec.Status, &rec.CreatedAt); scanErr != nil {
			return nil, fmt.Errorf("list notifications scan: %v", scanErr)
		}
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list notifications rows: %v", err)
	}
	return out, nil
}
