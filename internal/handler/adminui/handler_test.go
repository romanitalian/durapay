package adminui_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/romanitalian/durapay/internal/adminauth"
	"github.com/romanitalian/durapay/internal/alert"
	"github.com/romanitalian/durapay/internal/domain"
	"github.com/romanitalian/durapay/internal/handler/adminui"
	"github.com/romanitalian/durapay/internal/repo"
	"github.com/romanitalian/durapay/internal/service"
	"github.com/romanitalian/durapay/internal/telemetry"
)

type starterOK struct{}

func (starterOK) StartOrderPayment(_ context.Context, _ string) (string, error) {
	return "wf", nil
}

func TestLoginAndOrdersList(t *testing.T) {
	ctx := context.Background()
	orderRepo := repo.NewMemoryOrderRepository()
	userRepo := repo.NewMemoryAdminUserRepository()
	sessionRepo := repo.NewMemorySessionRepository()
	flags := repo.NewMemoryFeatureFlagRepository(true)
	logger := telemetry.NewLogger("info")
	fanout := alert.NewFanout(alert.NewLogEmail(logger), alert.NewMemorySMS(), alert.NewMemoryPush(), orderRepo, logger)
	svc := service.NewAdminService(orderRepo, userRepo, flags, starterOK{}, fanout, logger)
	authMgr := adminauth.NewManager(userRepo, sessionRepo, false)
	if err := authMgr.BootstrapAdmin(ctx, "admin@local", "admin"); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	_ = orderRepo.Create(ctx, domain.Order{
		ID: "ord-1", CustomerID: "c1", AmountCents: 500, Currency: "USD",
		Status: domain.OrderStatusPending, Email: "x@y.z",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	})

	h, err := adminui.NewHandler(svc, authMgr, nil, adminauth.AuthModeLocal, logger)
	if err != nil {
		t.Fatalf("handler: %v", err)
	}
	mux := http.NewServeMux()
	h.Routes(mux)

	form := url.Values{}
	form.Set("email", "admin@local")
	form.Set("password", "admin")
	loginReq := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	loginReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	loginRec := httptest.NewRecorder()
	mux.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusSeeOther {
		t.Fatalf("login status=%d body=%s", loginRec.Code, loginRec.Body.String())
	}
	cookie := loginRec.Result().Cookies()
	if len(cookie) == 0 {
		t.Fatal("expected session cookie")
	}

	listReq := httptest.NewRequest(http.MethodGet, "/orders", nil)
	for _, c := range cookie {
		listReq.AddCookie(c)
	}
	listRec := httptest.NewRecorder()
	mux.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("orders status=%d", listRec.Code)
	}
	if !strings.Contains(listRec.Body.String(), "ord-1") {
		t.Fatalf("expected order in body: %s", listRec.Body.String())
	}
}
