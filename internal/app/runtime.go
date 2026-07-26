package app

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/dbos-inc/dbos-transact-golang/dbos"
	orderv1 "github.com/romanitalian/durapay/api/gen/order/v1"
	"github.com/romanitalian/durapay/internal/alert"
	"github.com/romanitalian/durapay/internal/auth"
	"github.com/romanitalian/durapay/internal/circuitbreaker"
	"github.com/romanitalian/durapay/internal/config"
	"github.com/romanitalian/durapay/internal/featureflag"
	"github.com/romanitalian/durapay/internal/handler/grpcapi"
	"github.com/romanitalian/durapay/internal/handler/httpapi"
	"github.com/romanitalian/durapay/internal/natsx"
	"github.com/romanitalian/durapay/internal/payment"
	"github.com/romanitalian/durapay/internal/ratelimit"
	"github.com/romanitalian/durapay/internal/repo"
	"github.com/romanitalian/durapay/internal/service"
	"github.com/romanitalian/durapay/internal/telemetry"
	"github.com/romanitalian/durapay/internal/workflow"

	_ "github.com/jackc/pgx/v5/stdlib"
	"google.golang.org/grpc"
)

type Runtime struct {
	Cfg      config.Config
	Logger   *telemetry.Logger
	DB       *sql.DB
	Orders   repo.OrderRepository
	Pipeline *workflow.OrderPaymentPipeline
	Starter  workflow.Starter
	NATS     natsx.Publisher
	Flags    featureflag.Store
	Ready    bool
	Client   dbos.Client
}

func OpenSQLDB(databaseURL string) (*sql.DB, error) {
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, fmt.Errorf("open db: %v", err)
	}
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping db: %v", err)
	}
	return db, nil
}

func BuildRuntime(cfg config.Config, logger *telemetry.Logger, starterMode string) (*Runtime, error) {
	db, err := OpenSQLDB(cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	orderRepo := repo.NewPostgresOrderRepository(db)
	breaker := circuitbreaker.New(5, 30*time.Second)
	pay := payment.NewMockProvider(orderRepo, breaker)

	var publisher natsx.Publisher
	publisher, err = natsx.Connect(cfg.NATSURL, logger)
	if err != nil {
		logger.Warn("nats unavailable, using memory publisher", map[string]any{"error": err.Error()})
		publisher = natsx.NewMemoryPublisher()
	}

	emailSender := alert.EmailSender(alert.NewLogEmail(logger))
	if strings.Contains(cfg.MailhogSMTPAddr, "mailhog") {
		emailSender = alert.NewSMTPEmail(cfg.MailhogSMTPAddr, cfg.AlertEmailFrom)
	}
	fanout := alert.NewFanout(emailSender, alert.NewMemorySMS(), alert.NewMemoryPush(), orderRepo, logger)
	pipeline := workflow.NewOrderPaymentPipeline(workflow.Deps{
		Orders:   orderRepo,
		Payments: pay,
		NATS:     publisher,
		Alerts:   fanout,
		Logger:   logger,
	})

	rt := &Runtime{
		Cfg:      cfg,
		Logger:   logger,
		DB:       db,
		Orders:   orderRepo,
		Pipeline: pipeline,
		NATS:     publisher,
		Flags:    repo.NewPostgresFeatureFlagRepository(db, cfg.FeatureFlagsDefault),
		Ready:    true,
	}

	switch starterMode {
	case "client":
		client, clientErr := dbos.NewClient(context.Background(), dbos.ClientConfig{
			DatabaseURL: cfg.DBOSSystemDatabaseURL,
		})
		if clientErr != nil {
			rt.Close()
			return nil, fmt.Errorf("dbos client: %v", clientErr)
		}
		rt.Client = client
		rt.Starter = &workflow.ClientStarter{Client: client}
	default:
		rt.Starter = &workflow.SyncStarter{Pipeline: pipeline}
	}
	return rt, nil
}

func (rt *Runtime) Close() {
	if rt.Client != nil {
		rt.Client.Shutdown(5 * time.Second)
	}
	if rt.NATS != nil {
		rt.NATS.Close()
	}
	if rt.DB != nil {
		_ = rt.DB.Close()
	}
}

func (rt *Runtime) HTTPHandler() http.Handler {
	orderSvc := service.NewOrderService(rt.Orders, rt.Starter, rt.Logger)
	api := httpapi.NewHandler(orderSvc, rt.Logger, func() bool { return rt.Ready })
	mux := http.NewServeMux()
	api.Routes(mux)

	var validator auth.Validator = auth.DisabledValidator{}
	if !rt.Cfg.AuthDisabled && rt.Cfg.CognitoUserPoolID != "" {
		validator = auth.NewCognitoValidator(rt.Cfg.CognitoRegion, rt.Cfg.CognitoUserPoolID, rt.Cfg.CognitoClientID)
	}
	limiter := ratelimit.New(rt.Cfg.RateLimitRPS, rt.Cfg.RateLimitBurst)

	var handler http.Handler = mux
	handler = ratelimit.MW(limiter)(handler)
	handler = auth.MW(validator, rt.Cfg.AuthDisabled)(handler)
	return handler
}

func (rt *Runtime) ServeHTTP(ctx context.Context) error {
	srv := &http.Server{
		Addr:              rt.Cfg.HTTPAddr,
		Handler:           rt.HTTPHandler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		rt.Logger.Info("http listening", map[string]any{"addr": rt.Cfg.HTTPAddr})
		errCh <- srv.ListenAndServe()
	}()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		return nil
	case err := <-errCh:
		if err == http.ErrServerClosed {
			return nil
		}
		return err
	}
}

func (rt *Runtime) ServeGRPC(ctx context.Context) error {
	orderSvc := service.NewOrderService(rt.Orders, rt.Starter, rt.Logger)
	lis, err := net.Listen("tcp", rt.Cfg.GRPCAddr)
	if err != nil {
		return fmt.Errorf("grpc listen: %v", err)
	}
	server := grpc.NewServer()
	orderv1.RegisterOrderServiceServer(server, grpcapi.NewServer(orderSvc, rt.Logger))
	errCh := make(chan error, 1)
	go func() {
		rt.Logger.Info("grpc listening", map[string]any{"addr": rt.Cfg.GRPCAddr})
		errCh <- server.Serve(lis)
	}()
	select {
	case <-ctx.Done():
		server.GracefulStop()
		return nil
	case err := <-errCh:
		return err
	}
}
