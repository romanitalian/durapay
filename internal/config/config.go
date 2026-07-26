package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	AppName                 string
	HTTPAddr                string
	GRPCAddr                string
	AdminHTTPAddr           string
	DatabaseURL             string
	DBOSSystemDatabaseURL   string
	NATSURL                 string
	LogLevel                string
	AuthDisabled            bool
	CognitoRegion           string
	CognitoUserPoolID       string
	CognitoClientID         string
	OTELEndpoint            string
	MailhogSMTPAddr         string
	AlertEmailFrom          string
	RateLimitRPS            float64
	RateLimitBurst          int
	FeatureFlagsDefault     bool
	AdminAuthMode           string
	AdminBootstrapEmail     string
	AdminBootstrapPassword  string
	AdminSecureCookie       bool
	AdminCognitoDomain      string
	AdminCognitoClientID    string
	AdminCognitoClientSecret string
	AdminCognitoRedirectURI string
	AdminCognitoGroupAdmin  string
	AdminCognitoGroupOperator string
	AdminCognitoGroupViewer string
}

func Load() (Config, error) {
	cfg := Config{
		AppName:                   getenv("APP_NAME", "durapay"),
		HTTPAddr:                  getenv("HTTP_ADDR", ":8081"),
		GRPCAddr:                  getenv("GRPC_ADDR", ":9090"),
		AdminHTTPAddr:             getenv("ADMIN_HTTP_ADDR", ":8082"),
		DatabaseURL:               os.Getenv("DATABASE_URL"),
		DBOSSystemDatabaseURL:     os.Getenv("DBOS_SYSTEM_DATABASE_URL"),
		NATSURL:                   getenv("NATS_URL", "nats://localhost:4222"),
		LogLevel:                  getenv("LOG_LEVEL", "info"),
		AuthDisabled:              getenvBool("AUTH_DISABLED", false),
		CognitoRegion:             getenv("COGNITO_REGION", "eu-central-1"),
		CognitoUserPoolID:         os.Getenv("COGNITO_USER_POOL_ID"),
		CognitoClientID:           os.Getenv("COGNITO_CLIENT_ID"),
		OTELEndpoint:              getenv("OTEL_EXPORTER_OTLP_ENDPOINT", "localhost:4317"),
		MailhogSMTPAddr:           getenv("MAILHOG_SMTP_ADDR", "localhost:1025"),
		AlertEmailFrom:            getenv("ALERT_EMAIL_FROM", "noreply@durapay.local"),
		RateLimitRPS:              getenvFloat("RATE_LIMIT_RPS", 50),
		RateLimitBurst:            getenvInt("RATE_LIMIT_BURST", 100),
		FeatureFlagsDefault:       getenvBool("FEATURE_FLAGS_DEFAULT", true),
		AdminAuthMode:             getenv("ADMIN_AUTH_MODE", "local"),
		AdminBootstrapEmail:       getenv("ADMIN_BOOTSTRAP_EMAIL", "admin@local"),
		AdminBootstrapPassword:    getenv("ADMIN_BOOTSTRAP_PASSWORD", "admin"),
		AdminSecureCookie:         getenvBool("ADMIN_SECURE_COOKIE", false),
		AdminCognitoDomain:        os.Getenv("ADMIN_COGNITO_DOMAIN"),
		AdminCognitoClientID:      getenv("ADMIN_COGNITO_CLIENT_ID", os.Getenv("COGNITO_CLIENT_ID")),
		AdminCognitoClientSecret:  os.Getenv("ADMIN_COGNITO_CLIENT_SECRET"),
		AdminCognitoRedirectURI:   getenv("ADMIN_COGNITO_REDIRECT_URI", "http://localhost:18082/auth/callback"),
		AdminCognitoGroupAdmin:    getenv("ADMIN_COGNITO_GROUP_ADMIN", "admin"),
		AdminCognitoGroupOperator: getenv("ADMIN_COGNITO_GROUP_OPERATOR", "operator"),
		AdminCognitoGroupViewer:   getenv("ADMIN_COGNITO_GROUP_VIEWER", "viewer"),
	}

	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}
	if cfg.DBOSSystemDatabaseURL == "" {
		cfg.DBOSSystemDatabaseURL = cfg.DatabaseURL
	}
	return cfg, nil
}

func getenv(key, fallback string) string {
	v := os.Getenv(key)
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

func getenvBool(key string, fallback bool) bool {
	v := os.Getenv(key)
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return parsed
}

func getenvInt(key string, fallback int) int {
	v := os.Getenv(key)
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return parsed
}

func getenvFloat(key string, fallback float64) float64 {
	v := os.Getenv(key)
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	parsed, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return fallback
	}
	return parsed
}
