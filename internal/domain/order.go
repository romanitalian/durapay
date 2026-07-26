package domain

import "time"

const (
	OrderStatusPending   = "pending"
	OrderStatusReserved  = "reserved"
	OrderStatusPaid      = "paid"
	OrderStatusFailed    = "failed"
	OrderStatusNotifying = "notifying"
	OrderStatusCompleted = "completed"
)

type Order struct {
	ID           string
	CustomerID   string
	AmountCents  int64
	Currency     string
	Status       string
	Email        string
	Phone        string
	DeviceToken  string
	WorkflowID   string
	PaymentID    string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

type CreateOrderRQ struct {
	CustomerID  string
	AmountCents int64
	Currency    string
	Email       string
	Phone       string
	DeviceToken string
}

type CreateOrderRS struct {
	OrderID    string
	WorkflowID string
	Status     string
}

type GetOrderRS struct {
	Order Order
}

type PaymentCharge struct {
	IdempotencyKey string
	OrderID        string
	PaymentID      string
	AmountCents    int64
	Status         string
	CreatedAt      time.Time
}

type NotificationRecord struct {
	ID          int64
	OrderID     string
	Channel     string
	Destination string
	Status      string
	CreatedAt   time.Time
}

type OrderListFilter struct {
	Status string
	Limit  int
	Offset int
}

type FeatureFlag struct {
	Name      string
	Enabled   bool
	UpdatedAt time.Time
	UpdatedBy string
}

const (
	AdminRoleAdmin    = "admin"
	AdminRoleOperator = "operator"
	AdminRoleViewer   = "viewer"
)

type AdminUser struct {
	ID           string
	Email        string
	PasswordHash string
	Role         string
	Active       bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

type AdminSession struct {
	ID         string
	UserID     string
	CSRFSecret string
	ExpiresAt  time.Time
	CreatedAt  time.Time
}
