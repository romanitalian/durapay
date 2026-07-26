package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/romanitalian/durapay/internal/adminauth"
	"github.com/romanitalian/durapay/internal/alert"
	"github.com/romanitalian/durapay/internal/domain"
	"github.com/romanitalian/durapay/internal/repo"
	"github.com/romanitalian/durapay/internal/telemetry"
	"github.com/romanitalian/durapay/internal/workflow"
)

type AdminService struct {
	orders  repo.OrderRepository
	users   repo.AdminUserRepository
	flags   repo.FeatureFlagRepository
	starter workflow.Starter
	alerts  alert.Notifier
	logger  *telemetry.Logger
}

func NewAdminService(
	orders repo.OrderRepository,
	users repo.AdminUserRepository,
	flags repo.FeatureFlagRepository,
	starter workflow.Starter,
	alerts alert.Notifier,
	logger *telemetry.Logger,
) *AdminService {
	return &AdminService{
		orders:  orders,
		users:   users,
		flags:   flags,
		starter: starter,
		alerts:  alerts,
		logger:  logger,
	}
}

func (s *AdminService) Dashboard(ctx context.Context) (map[string]int64, error) {
	return s.orders.CountByStatus(ctx)
}

func (s *AdminService) ListOrders(ctx context.Context, filter domain.OrderListFilter) ([]domain.Order, int, error) {
	orders, err := s.orders.ListOrders(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	total, err := s.orders.CountOrders(ctx, filter.Status)
	if err != nil {
		return nil, 0, err
	}
	return orders, total, nil
}

type OrderDetailRS struct {
	Order         domain.Order
	Charges       []domain.PaymentCharge
	Notifications []domain.NotificationRecord
}

func (s *AdminService) GetOrderDetail(ctx context.Context, id string) (OrderDetailRS, error) {
	order, err := s.orders.GetByID(ctx, id)
	if err != nil {
		return OrderDetailRS{}, err
	}
	charges, err := s.orders.ListChargesByOrderID(ctx, id)
	if err != nil {
		return OrderDetailRS{}, err
	}
	notes, err := s.orders.ListNotificationsByOrderID(ctx, id)
	if err != nil {
		return OrderDetailRS{}, err
	}
	return OrderDetailRS{Order: order, Charges: charges, Notifications: notes}, nil
}

func (s *AdminService) CancelOrder(ctx context.Context, id string) error {
	order, err := s.orders.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if order.Status == domain.OrderStatusCompleted {
		return fmt.Errorf("cannot cancel completed order")
	}
	if order.Status == domain.OrderStatusFailed {
		return fmt.Errorf("order already failed")
	}
	if err := s.orders.UpdateStatus(ctx, id, domain.OrderStatusFailed); err != nil {
		return err
	}
	s.logger.Info("admin cancelled order", map[string]any{"order_id": id})
	return nil
}

func (s *AdminService) RetryOrder(ctx context.Context, id string) error {
	order, err := s.orders.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if order.Status != domain.OrderStatusFailed {
		return fmt.Errorf("retry only allowed for failed orders")
	}
	if err := s.orders.UpdateStatus(ctx, id, domain.OrderStatusPending); err != nil {
		return err
	}
	workflowID, err := s.starter.StartOrderPayment(ctx, id)
	if err != nil {
		_ = s.orders.UpdateStatus(ctx, id, domain.OrderStatusFailed)
		return err
	}
	if err := s.orders.UpdateWorkflowID(ctx, id, workflowID); err != nil {
		return err
	}
	s.logger.Info("admin retried order", map[string]any{"order_id": id, "workflow_id": workflowID})
	return nil
}

func (s *AdminService) ResendNotify(ctx context.Context, id string) error {
	order, err := s.orders.GetByID(ctx, id)
	if err != nil {
		return err
	}
	var msg strings.Builder
	msg.WriteString("Order ")
	msg.WriteString(order.ID)
	msg.WriteString(" payment notification (resend)")
	return s.alerts.NotifyAll(ctx, alert.NotifyRQ{
		OrderID:     order.ID,
		Email:       order.Email,
		Phone:       order.Phone,
		DeviceToken: order.DeviceToken,
		Message:     msg.String(),
	})
}

func (s *AdminService) ListFlags(ctx context.Context) ([]domain.FeatureFlag, error) {
	return s.flags.List(ctx)
}

func (s *AdminService) SetFlag(ctx context.Context, name string, enabled bool, updatedBy string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("flag name required")
	}
	return s.flags.Set(ctx, name, enabled, updatedBy)
}

func (s *AdminService) ListUsers(ctx context.Context) ([]domain.AdminUser, error) {
	return s.users.List(ctx)
}

type CreateAdminUserRQ struct {
	Email    string
	Password string
	Role     string
}

func (s *AdminService) CreateUser(ctx context.Context, rq CreateAdminUserRQ) error {
	email := strings.ToLower(strings.TrimSpace(rq.Email))
	if email == "" {
		return fmt.Errorf("email required")
	}
	if !adminauth.ValidRole(rq.Role) {
		return fmt.Errorf("invalid role")
	}
	hash := ""
	if rq.Password != "" {
		var err error
		hash, err = adminauth.HashPassword(rq.Password)
		if err != nil {
			return err
		}
	}
	now := time.Now().UTC()
	return s.users.Create(ctx, domain.AdminUser{
		ID:           uuid.NewString(),
		Email:        email,
		PasswordHash: hash,
		Role:         rq.Role,
		Active:       true,
		CreatedAt:    now,
		UpdatedAt:    now,
	})
}

type UpdateAdminUserRQ struct {
	ID       string
	Email    string
	Password string
	Role     string
	Active   bool
}

func (s *AdminService) UpdateUser(ctx context.Context, rq UpdateAdminUserRQ) error {
	user, err := s.users.GetByID(ctx, rq.ID)
	if err != nil {
		return err
	}
	if rq.Email != "" {
		user.Email = strings.ToLower(strings.TrimSpace(rq.Email))
	}
	if rq.Role != "" {
		if !adminauth.ValidRole(rq.Role) {
			return fmt.Errorf("invalid role")
		}
		user.Role = rq.Role
	}
	if rq.Password != "" {
		hash, err := adminauth.HashPassword(rq.Password)
		if err != nil {
			return err
		}
		user.PasswordHash = hash
	}
	user.Active = rq.Active
	return s.users.Update(ctx, user)
}
