package alert

import (
	"context"
	"fmt"
	"net/smtp"
	"strings"
	"sync"

	"github.com/romanitalian/durapay/internal/domain"
	"github.com/romanitalian/durapay/internal/repo"
	"github.com/romanitalian/durapay/internal/telemetry"
)

type NotifyRQ struct {
	OrderID     string
	Email       string
	Phone       string
	DeviceToken string
	Message     string
}

type Notifier interface {
	NotifyAll(ctx context.Context, rq NotifyRQ) error
}

type Fanout struct {
	email  EmailSender
	sms    SMSSender
	push   PushSender
	repo   repo.OrderRepository
	logger *telemetry.Logger
}

func NewFanout(email EmailSender, sms SMSSender, push PushSender, orderRepo repo.OrderRepository, logger *telemetry.Logger) *Fanout {
	return &Fanout{email: email, sms: sms, push: push, repo: orderRepo, logger: logger}
}

func (f *Fanout) NotifyAll(ctx context.Context, rq NotifyRQ) error {
	if rq.Email != "" {
		if err := f.email.Send(ctx, rq.Email, rq.Message); err != nil {
			f.logger.Error("email notify failed", map[string]any{"error": err.Error(), "order_id": rq.OrderID})
			return err
		}
		_ = f.repo.SaveNotification(ctx, domain.NotificationRecord{
			OrderID: rq.OrderID, Channel: "email", Destination: rq.Email, Status: "sent",
		})
	}
	if rq.Phone != "" {
		if err := f.sms.Send(ctx, rq.Phone, rq.Message); err != nil {
			f.logger.Error("sms notify failed", map[string]any{"error": err.Error(), "order_id": rq.OrderID})
			return err
		}
		_ = f.repo.SaveNotification(ctx, domain.NotificationRecord{
			OrderID: rq.OrderID, Channel: "sms", Destination: rq.Phone, Status: "sent",
		})
	}
	if rq.DeviceToken != "" {
		if err := f.push.Send(ctx, rq.DeviceToken, rq.Message); err != nil {
			f.logger.Error("push notify failed", map[string]any{"error": err.Error(), "order_id": rq.OrderID})
			return err
		}
		_ = f.repo.SaveNotification(ctx, domain.NotificationRecord{
			OrderID: rq.OrderID, Channel: "push", Destination: rq.DeviceToken, Status: "sent",
		})
	}
	return nil
}

type EmailSender interface {
	Send(ctx context.Context, to, body string) error
}

type SMSSender interface {
	Send(ctx context.Context, phone, body string) error
}

type PushSender interface {
	Send(ctx context.Context, deviceToken, body string) error
}

type SMTPEmail struct {
	addr string
	from string
}

func NewSMTPEmail(addr, from string) *SMTPEmail {
	return &SMTPEmail{addr: addr, from: from}
}

func (s *SMTPEmail) Send(_ context.Context, to, body string) error {
	var msg strings.Builder
	msg.WriteString("From: ")
	msg.WriteString(s.from)
	msg.WriteString("\r\nTo: ")
	msg.WriteString(to)
	msg.WriteString("\r\nSubject: Order update\r\n\r\n")
	msg.WriteString(body)
	return smtp.SendMail(s.addr, nil, s.from, []string{to}, []byte(msg.String()))
}

type MemorySMS struct {
	mu   sync.Mutex
	Sent []string
}

func NewMemorySMS() *MemorySMS {
	return &MemorySMS{}
}

func (s *MemorySMS) Send(_ context.Context, phone, body string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var b strings.Builder
	b.WriteString(phone)
	b.WriteString("|")
	b.WriteString(body)
	s.Sent = append(s.Sent, b.String())
	return nil
}

type MemoryPush struct {
	mu   sync.Mutex
	Sent []string
}

func NewMemoryPush() *MemoryPush {
	return &MemoryPush{}
}

func (p *MemoryPush) Send(_ context.Context, deviceToken, body string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	var b strings.Builder
	b.WriteString(deviceToken)
	b.WriteString("|")
	b.WriteString(body)
	p.Sent = append(p.Sent, b.String())
	return nil
}

type LogEmail struct {
	logger *telemetry.Logger
	mu     sync.Mutex
	Sent   []string
}

func NewLogEmail(logger *telemetry.Logger) *LogEmail {
	return &LogEmail{logger: logger}
}

func (e *LogEmail) Send(_ context.Context, to, body string) error {
	e.mu.Lock()
	e.Sent = append(e.Sent, fmt.Sprintf("%s|%s", to, body))
	e.mu.Unlock()
	e.logger.Info("email sent", map[string]any{"to": to})
	return nil
}
