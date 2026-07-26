package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/dbos-inc/dbos-transact-golang/dbos"
	"github.com/romanitalian/durapay/internal/app"
	"github.com/romanitalian/durapay/internal/config"
	"github.com/romanitalian/durapay/internal/telemetry"
	"github.com/romanitalian/durapay/internal/workflow"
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
	logger := telemetry.NewLogger(cfg.LogLevel).With(map[string]any{"service": "worker"})

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	shutdownTracer, err := telemetry.InitTracer(ctx, cfg.AppName+"-worker", cfg.OTELEndpoint)
	if err != nil {
		logger.Warn("tracer init failed", map[string]any{"error": err.Error()})
		shutdownTracer = telemetry.NoopShutdown
	}
	defer func() { _ = shutdownTracer(context.Background()) }()

	rt, err := app.BuildRuntime(cfg, logger, "sync")
	if err != nil {
		return err
	}
	defer rt.Close()

	dbosCtx, err := dbos.NewDBOSContext(ctx, dbos.Config{
		AppName:            cfg.AppName,
		DatabaseURL:        cfg.DBOSSystemDatabaseURL,
		ApplicationVersion: workflow.AppVersion,
	})
	if err != nil {
		return fmt.Errorf("dbos context: %v", err)
	}
	if err := workflow.Register(dbosCtx, rt.Pipeline, logger); err != nil {
		return err
	}
	if err := dbos.Launch(dbosCtx); err != nil {
		return fmt.Errorf("dbos launch: %v", err)
	}
	logger.Info("worker launched", map[string]any{"queues": []string{workflow.QueuePayments, workflow.QueueNotifications}})

	<-ctx.Done()
	logger.Info("shutting down worker", map[string]any{})
	dbos.Shutdown(dbosCtx, 10*time.Second)
	return nil
}
