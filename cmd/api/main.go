package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/romanitalian/durapay/internal/app"
	"github.com/romanitalian/durapay/internal/config"
	"github.com/romanitalian/durapay/internal/telemetry"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, `{"level":"error","msg":"%s"}`+"\n", err.Error())
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger := telemetry.NewLogger(cfg.LogLevel).With(map[string]any{"service": "api"})

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	shutdownTracer, err := telemetry.InitTracer(ctx, cfg.AppName+"-api", cfg.OTELEndpoint)
	if err != nil {
		logger.Warn("tracer init failed", map[string]any{"error": err.Error()})
		shutdownTracer = telemetry.NoopShutdown
	}
	defer func() { _ = shutdownTracer(context.Background()) }()

	starterMode := os.Getenv("WORKFLOW_STARTER")
	if starterMode == "" {
		starterMode = "client"
	}
	rt, err := app.BuildRuntime(cfg, logger, starterMode)
	if err != nil {
		return err
	}
	defer rt.Close()

	errCh := make(chan error, 2)
	go func() { errCh <- rt.ServeHTTP(ctx) }()
	go func() { errCh <- rt.ServeGRPC(ctx) }()

	select {
	case <-ctx.Done():
		logger.Info("shutting down api", map[string]any{})
		return nil
	case err := <-errCh:
		return err
	}
}
