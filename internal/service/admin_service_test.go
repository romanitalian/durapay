package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/romanitalian/durapay/internal/alert"
	"github.com/romanitalian/durapay/internal/domain"
	"github.com/romanitalian/durapay/internal/repo"
	"github.com/romanitalian/durapay/internal/service"
	"github.com/romanitalian/durapay/internal/telemetry"
)

type stubStarter struct {
	id  string
	err error
}

func (s stubStarter) StartOrderPayment(_ context.Context, _ string) (string, error) {
	return s.id, s.err
}

func TestAdminCancelRetryResend(t *testing.T) {
	ctx := context.Background()
	orderRepo := repo.NewMemoryOrderRepository()
	userRepo := repo.NewMemoryAdminUserRepository()
	flags := repo.NewMemoryFeatureFlagRepository(true)
	logger := telemetry.NewLogger("info")
	fanout := alert.NewFanout(alert.NewLogEmail(logger), alert.NewMemorySMS(), alert.NewMemoryPush(), orderRepo, logger)
	svc := service.NewAdminService(orderRepo, userRepo, flags, stubStarter{id: "wf-retry"}, fanout, logger)

	now := time.Now().UTC()
	order := domain.Order{
		ID: "o1", CustomerID: "c1", AmountCents: 100, Currency: "USD",
		Status: domain.OrderStatusPaid, Email: "a@b.c", Phone: "+1", DeviceToken: "d",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := orderRepo.Create(ctx, order); err != nil {
		t.Fatalf("create: %v", err)
	}

	if err := svc.CancelOrder(ctx, "o1"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	got, _ := orderRepo.GetByID(ctx, "o1")
	if got.Status != domain.OrderStatusFailed {
		t.Fatalf("status=%s", got.Status)
	}

	if err := svc.RetryOrder(ctx, "o1"); err != nil {
		t.Fatalf("retry: %v", err)
	}
	got, _ = orderRepo.GetByID(ctx, "o1")
	if got.WorkflowID != "wf-retry" {
		t.Fatalf("workflow=%s", got.WorkflowID)
	}

	if err := svc.ResendNotify(ctx, "o1"); err != nil {
		t.Fatalf("resend: %v", err)
	}
	notes := orderRepo.Notifications()
	if len(notes) == 0 {
		t.Fatal("expected notifications")
	}
}

func TestAdminCancelCompletedForbidden(t *testing.T) {
	ctx := context.Background()
	orderRepo := repo.NewMemoryOrderRepository()
	svc := service.NewAdminService(
		orderRepo,
		repo.NewMemoryAdminUserRepository(),
		repo.NewMemoryFeatureFlagRepository(true),
		stubStarter{},
		alert.NewFanout(alert.NewLogEmail(telemetry.NewLogger("info")), alert.NewMemorySMS(), alert.NewMemoryPush(), orderRepo, telemetry.NewLogger("info")),
		telemetry.NewLogger("info"),
	)
	_ = orderRepo.Create(ctx, domain.Order{
		ID: "o2", CustomerID: "c", AmountCents: 1, Currency: "USD",
		Status: domain.OrderStatusCompleted, Email: "a@b.c",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	})
	if err := svc.CancelOrder(ctx, "o2"); err == nil {
		t.Fatal("expected error")
	}
}

func TestAdminFlagsAndUsers(t *testing.T) {
	ctx := context.Background()
	svc := service.NewAdminService(
		repo.NewMemoryOrderRepository(),
		repo.NewMemoryAdminUserRepository(),
		repo.NewMemoryFeatureFlagRepository(true),
		stubStarter{},
		nil,
		telemetry.NewLogger("info"),
	)
	if err := svc.SetFlag(ctx, "payments", false, "admin@local"); err != nil {
		t.Fatalf("set flag: %v", err)
	}
	flags, err := svc.ListFlags(ctx)
	if err != nil || len(flags) != 1 || flags[0].Enabled {
		t.Fatalf("flags=%v err=%v", flags, err)
	}
	if err := svc.CreateUser(ctx, service.CreateAdminUserRQ{
		Email: "op@local", Password: "secret", Role: domain.AdminRoleOperator,
	}); err != nil {
		t.Fatalf("create user: %v", err)
	}
	users, err := svc.ListUsers(ctx)
	if err != nil || len(users) != 1 {
		t.Fatalf("users=%v err=%v", users, err)
	}
}
