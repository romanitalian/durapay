package bdd_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
	"github.com/google/uuid"
	"github.com/romanitalian/durapay/internal/alert"
	"github.com/romanitalian/durapay/internal/circuitbreaker"
	"github.com/romanitalian/durapay/internal/domain"
	"github.com/romanitalian/durapay/internal/natsx"
	"github.com/romanitalian/durapay/internal/payment"
	"github.com/romanitalian/durapay/internal/repo"
	"github.com/romanitalian/durapay/internal/telemetry"
	"github.com/romanitalian/durapay/internal/workflow"
)

type bddState struct {
	repo     *repo.MemoryOrderRepository
	pipeline *workflow.OrderPaymentPipeline
	nats     *natsx.MemoryPublisher
	orderID  string
	lastErr  error
}

func (s *bddState) reset() {
	logger := telemetry.NewLogger("info")
	s.repo = repo.NewMemoryOrderRepository()
	s.nats = natsx.NewMemoryPublisher()
	s.pipeline = workflow.NewOrderPaymentPipeline(workflow.Deps{
		Orders:   s.repo,
		Payments: payment.NewMockProvider(s.repo, circuitbreaker.New(3, time.Second)),
		NATS:     s.nats,
		Alerts: alert.NewFanout(
			alert.NewLogEmail(logger),
			alert.NewMemorySMS(),
			alert.NewMemoryPush(),
			s.repo,
			logger,
		),
		Logger: logger,
	})
	s.orderID = ""
	s.lastErr = nil
}

func (s *bddState) aPendingOrder(customer, amount, email string) error {
	s.reset()
	var cents int64
	for _, ch := range amount {
		if ch < '0' || ch > '9' {
			continue
		}
		cents = cents*10 + int64(ch-'0')
	}
	s.orderID = uuid.NewString()
	now := time.Now().UTC()
	return s.repo.Create(context.Background(), domain.Order{
		ID: s.orderID, CustomerID: customer, AmountCents: cents, Currency: "USD",
		Status: domain.OrderStatusPending, Email: email, Phone: "+1999", DeviceToken: "tok",
		CreatedAt: now, UpdatedAt: now,
	})
}

func (s *bddState) workflowRuns() error {
	_, s.lastErr = s.pipeline.Run(context.Background(), workflow.OrderPaymentInput{OrderID: s.orderID})
	return s.lastErr
}

func (s *bddState) orderStatusShouldBe(status string) error {
	o, err := s.repo.GetByID(context.Background(), s.orderID)
	if err != nil {
		return err
	}
	if o.Status != status {
		return &mismatchError{want: status, got: o.Status}
	}
	return nil
}

type mismatchError struct{ want, got string }

func (e *mismatchError) Error() string {
	var b strings.Builder
	b.WriteString("status want=")
	b.WriteString(e.want)
	b.WriteString(" got=")
	b.WriteString(e.got)
	return b.String()
}

func (s *bddState) paymentChargeExists() error {
	n, err := s.repo.CountCharges(context.Background(), s.orderID)
	if err != nil {
		return err
	}
	if n < 1 {
		return &mismatchError{want: ">=1", got: "0"}
	}
	return nil
}

func (s *bddState) orderPaidPublished() error {
	if len(s.nats.Events) < 1 {
		return &mismatchError{want: "event", got: "none"}
	}
	return nil
}

func (s *bddState) notificationsSent(channels string) error {
	want := strings.Split(channels, ",")
	got := map[string]bool{}
	for _, n := range s.repo.Notifications() {
		got[n.Channel] = true
	}
	for _, ch := range want {
		ch = strings.TrimSpace(ch)
		if !got[ch] {
			return &mismatchError{want: ch, got: "missing"}
		}
	}
	return nil
}

func TestFeatures(t *testing.T) {
	suite := godog.TestSuite{
		Name: "durapay",
		ScenarioInitializer: func(ctx *godog.ScenarioContext) {
			state := &bddState{}
			ctx.Step(`^a pending order for customer "([^"]*)" amount (\d+) email "([^"]*)"$`, state.aPendingOrder)
			ctx.Step(`^the order payment workflow runs$`, state.workflowRuns)
			ctx.Step(`^the order status should be "([^"]*)"$`, state.orderStatusShouldBe)
			ctx.Step(`^a payment charge should exist$`, state.paymentChargeExists)
			ctx.Step(`^an order paid event should be published$`, state.orderPaidPublished)
			ctx.Step(`^notifications should be sent on channels "([^"]*)"$`, state.notificationsSent)
		},
		Options: &godog.Options{
			Format:   "pretty",
			Paths:    []string{"features"},
			TestingT: t,
		},
	}
	if suite.Run() != 0 {
		t.Fatal("bdd failed")
	}
}

func TestMain(m *testing.M) {
	os.Exit(m.Run())
}
