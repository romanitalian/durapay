package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/romanitalian/durapay/internal/domain"
	"github.com/romanitalian/durapay/internal/repo"
	"github.com/romanitalian/durapay/internal/service"
	"github.com/romanitalian/durapay/internal/telemetry"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
)

type Handler struct {
	orders *service.OrderService
	logger *telemetry.Logger
	ready  func() bool
}

func NewHandler(orders *service.OrderService, logger *telemetry.Logger, ready func() bool) *Handler {
	return &Handler{orders: orders, logger: logger, ready: ready}
}

func (h *Handler) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", h.healthz)
	mux.HandleFunc("GET /readyz", h.readyz)
	mux.Handle("GET /metrics", telemetry.MetricsHandler())
	mux.HandleFunc("GET /openapi.yaml", h.openapi)
	mux.HandleFunc("POST /v1/orders", h.createOrder)
	mux.HandleFunc("GET /v1/orders/{id}", h.getOrder)
}

func (h *Handler) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (h *Handler) readyz(w http.ResponseWriter, _ *http.Request) {
	if h.ready != nil && !h.ready() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "not_ready"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ready"})
}

type createOrderBodyRQ struct {
	CustomerID  string `json:"customer_id"`
	AmountCents int64  `json:"amount_cents"`
	Currency    string `json:"currency"`
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	DeviceToken string `json:"device_token"`
}

type createOrderBodyRS struct {
	OrderID    string `json:"order_id"`
	WorkflowID string `json:"workflow_id"`
	Status     string `json:"status"`
}

type getOrderBodyRS struct {
	ID          string `json:"id"`
	CustomerID  string `json:"customer_id"`
	AmountCents int64  `json:"amount_cents"`
	Currency    string `json:"currency"`
	Status      string `json:"status"`
	Email       string `json:"email"`
	WorkflowID  string `json:"workflow_id"`
	PaymentID   string `json:"payment_id"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

func (h *Handler) createOrder(w http.ResponseWriter, r *http.Request) {
	tr := otel.Tracer("durapay/http")
	ctx, span := tr.Start(r.Context(), "POST /v1/orders")
	defer span.End()

	var body createOrderBodyRQ
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		telemetry.HTTPRequests.WithLabelValues(r.Method, "/v1/orders", "400").Inc()
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	rs, err := h.orders.CreateOrder(ctx, domain.CreateOrderRQ{
		CustomerID:  body.CustomerID,
		AmountCents: body.AmountCents,
		Currency:    body.Currency,
		Email:       body.Email,
		Phone:       body.Phone,
		DeviceToken: body.DeviceToken,
	})
	if err != nil {
		h.logger.Error("create order failed", map[string]any{"error": err.Error()})
		span.SetAttributes(attribute.String("error", err.Error()))
		telemetry.HTTPRequests.WithLabelValues(r.Method, "/v1/orders", "400").Inc()
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	telemetry.HTTPRequests.WithLabelValues(r.Method, "/v1/orders", "202").Inc()
	writeJSON(w, http.StatusAccepted, createOrderBodyRS{
		OrderID:    rs.OrderID,
		WorkflowID: rs.WorkflowID,
		Status:     rs.Status,
	})
}

func (h *Handler) getOrder(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if strings.TrimSpace(id) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "id required"})
		return
	}
	rs, err := h.orders.GetOrder(r.Context(), id)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			telemetry.HTTPRequests.WithLabelValues(r.Method, "/v1/orders/{id}", "404").Inc()
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
			return
		}
		h.logger.Error("get order failed", map[string]any{"error": err.Error()})
		telemetry.HTTPRequests.WithLabelValues(r.Method, "/v1/orders/{id}", "500").Inc()
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "internal error"})
		return
	}
	o := rs.Order
	telemetry.HTTPRequests.WithLabelValues(r.Method, "/v1/orders/{id}", "200").Inc()
	writeJSON(w, http.StatusOK, getOrderBodyRS{
		ID:          o.ID,
		CustomerID:  o.CustomerID,
		AmountCents: o.AmountCents,
		Currency:    o.Currency,
		Status:      o.Status,
		Email:       o.Email,
		WorkflowID:  o.WorkflowID,
		PaymentID:   o.PaymentID,
		CreatedAt:   o.CreatedAt.Format(time.RFC3339),
		UpdatedAt:   o.UpdatedAt.Format(time.RFC3339),
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
