package grpcapi

import (
	"context"
	"errors"
	"time"

	orderv1 "github.com/romanitalian/durapay/api/gen/order/v1"
	"github.com/romanitalian/durapay/internal/domain"
	"github.com/romanitalian/durapay/internal/repo"
	"github.com/romanitalian/durapay/internal/service"
	"github.com/romanitalian/durapay/internal/telemetry"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Server struct {
	orderv1.UnimplementedOrderServiceServer
	orders *service.OrderService
	logger *telemetry.Logger
}

func NewServer(orders *service.OrderService, logger *telemetry.Logger) *Server {
	return &Server{orders: orders, logger: logger}
}

func (s *Server) CreateOrder(ctx context.Context, rq *orderv1.CreateOrderRQ) (*orderv1.CreateOrderRS, error) {
	rs, err := s.orders.CreateOrder(ctx, domain.CreateOrderRQ{
		CustomerID:  rq.GetCustomerId(),
		AmountCents: rq.GetAmountCents(),
		Currency:    rq.GetCurrency(),
		Email:       rq.GetEmail(),
		Phone:       rq.GetPhone(),
		DeviceToken: rq.GetDeviceToken(),
	})
	if err != nil {
		s.logger.Error("grpc create order failed", map[string]any{"error": err.Error()})
		return nil, status.Errorf(codes.InvalidArgument, "%s", err.Error())
	}
	return &orderv1.CreateOrderRS{
		OrderId:    rs.OrderID,
		WorkflowId: rs.WorkflowID,
		Status:     rs.Status,
	}, nil
}

func (s *Server) GetOrder(ctx context.Context, rq *orderv1.GetOrderRQ) (*orderv1.GetOrderRS, error) {
	rs, err := s.orders.GetOrder(ctx, rq.GetId())
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "not found")
		}
		s.logger.Error("grpc get order failed", map[string]any{"error": err.Error()})
		return nil, status.Error(codes.Internal, "internal error")
	}
	o := rs.Order
	return &orderv1.GetOrderRS{
		Id:          o.ID,
		CustomerId:  o.CustomerID,
		AmountCents: o.AmountCents,
		Currency:    o.Currency,
		Status:      o.Status,
		Email:       o.Email,
		WorkflowId:  o.WorkflowID,
		PaymentId:   o.PaymentID,
		CreatedAt:   o.CreatedAt.Format(time.RFC3339),
		UpdatedAt:   o.UpdatedAt.Format(time.RFC3339),
	}, nil
}
