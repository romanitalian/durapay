package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/dbos-inc/dbos-transact-golang/dbos"
	"github.com/romanitalian/durapay/internal/adminauth"
	"github.com/romanitalian/durapay/internal/alert"
	"github.com/romanitalian/durapay/internal/app"
	"github.com/romanitalian/durapay/internal/config"
	"github.com/romanitalian/durapay/internal/handler/adminui"
	"github.com/romanitalian/durapay/internal/natsx"
	"github.com/romanitalian/durapay/internal/repo"
	"github.com/romanitalian/durapay/internal/service"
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
	logger := telemetry.NewLogger(cfg.LogLevel).With(map[string]any{"service": "admin"})

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	db, err := app.OpenSQLDB(cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()

	orderRepo := repo.NewPostgresOrderRepository(db)
	userRepo := repo.NewPostgresAdminUserRepository(db)
	sessionRepo := repo.NewPostgresSessionRepository(db)
	flagRepo := repo.NewPostgresFeatureFlagRepository(db, cfg.FeatureFlagsDefault)

	authMgr := adminauth.NewManager(userRepo, sessionRepo, cfg.AdminSecureCookie)
	if cfg.AdminAuthMode == adminauth.AuthModeLocal {
		if err := authMgr.BootstrapAdmin(ctx, cfg.AdminBootstrapEmail, cfg.AdminBootstrapPassword); err != nil {
			return fmt.Errorf("bootstrap admin: %v", err)
		}
	}

	var publisher natsx.Publisher
	publisher, err = natsx.Connect(cfg.NATSURL, logger)
	if err != nil {
		logger.Warn("nats unavailable, using memory publisher", map[string]any{"error": err.Error()})
		publisher = natsx.NewMemoryPublisher()
	}
	defer publisher.Close()

	emailSender := alert.EmailSender(alert.NewLogEmail(logger))
	if strings.Contains(cfg.MailhogSMTPAddr, "mailhog") || strings.Contains(cfg.MailhogSMTPAddr, "localhost") {
		emailSender = alert.NewSMTPEmail(cfg.MailhogSMTPAddr, cfg.AlertEmailFrom)
	}
	fanout := alert.NewFanout(emailSender, alert.NewMemorySMS(), alert.NewMemoryPush(), orderRepo, logger)

	client, err := dbos.NewClient(context.Background(), dbos.ClientConfig{
		DatabaseURL: cfg.DBOSSystemDatabaseURL,
	})
	if err != nil {
		return fmt.Errorf("dbos client: %v", err)
	}
	defer client.Shutdown(5 * time.Second)

	starter := &workflow.ClientStarter{Client: client}
	adminSvc := service.NewAdminService(orderRepo, userRepo, flagRepo, starter, fanout, logger)

	var cognitoOIDC *adminauth.CognitoOIDC
	if cfg.AdminAuthMode == adminauth.AuthModeCognito {
		cognitoOIDC = adminauth.NewCognitoOIDC(adminauth.CognitoConfig{
			Region:        cfg.CognitoRegion,
			UserPoolID:    cfg.CognitoUserPoolID,
			ClientID:      cfg.AdminCognitoClientID,
			ClientSecret:  cfg.AdminCognitoClientSecret,
			Domain:        cfg.AdminCognitoDomain,
			RedirectURI:   cfg.AdminCognitoRedirectURI,
			GroupAdmin:    cfg.AdminCognitoGroupAdmin,
			GroupOperator: cfg.AdminCognitoGroupOperator,
			GroupViewer:   cfg.AdminCognitoGroupViewer,
		}, userRepo)
	}

	ui, err := adminui.NewHandler(adminSvc, authMgr, cognitoOIDC, cfg.AdminAuthMode, logger)
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	ui.Routes(mux)

	srv := &http.Server{
		Addr:              cfg.AdminHTTPAddr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("admin http listening", map[string]any{"addr": cfg.AdminHTTPAddr, "auth_mode": cfg.AdminAuthMode})
		errCh <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutting down admin", map[string]any{})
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
