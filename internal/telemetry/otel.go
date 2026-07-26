package telemetry

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.24.0"
	"google.golang.org/grpc/credentials/insecure"
)

var (
	HTTPRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "durapay_http_requests_total",
		Help: "Total HTTP requests",
	}, []string{"method", "path", "status"})

	WorkflowRuns = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "durapay_workflow_runs_total",
		Help: "DBOS workflow runs",
	}, []string{"workflow", "result"})

	PaymentCharges = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "durapay_payment_charges_total",
		Help: "Payment charge attempts",
	}, []string{"result"})
)

func MetricsHandler() http.Handler {
	return promhttp.Handler()
}

func InitTracer(ctx context.Context, appName, endpoint string) (ShutdownFunc, error) {
	if endpoint == "" {
		return NoopShutdown, nil
	}
	exporter, err := otlptracegrpc.New(ctx,
		otlptracegrpc.WithEndpoint(endpoint),
		otlptracegrpc.WithTLSCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return nil, fmt.Errorf("otlp exporter: %v", err)
	}
	res, err := resource.New(ctx,
		resource.WithAttributes(semconv.ServiceName(appName)),
	)
	if err != nil {
		return nil, fmt.Errorf("otel resource: %v", err)
	}
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(res),
	)
	otel.SetTracerProvider(tp)
	return func(shutdownCtx context.Context) error {
		c, cancel := context.WithTimeout(shutdownCtx, 5*time.Second)
		defer cancel()
		return tp.Shutdown(c)
	}, nil
}
