package ratelimit_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/romanitalian/durapay/internal/ratelimit"
)

func TestLimiterAllowsBurst(t *testing.T) {
	l := ratelimit.New(1, 2)
	if !l.Allow() || !l.Allow() {
		t.Fatal("expected burst allow")
	}
	if l.Allow() {
		t.Fatal("expected deny after burst")
	}
}

func TestRateLimitMW(t *testing.T) {
	l := ratelimit.New(1, 1)
	h := ratelimit.MW(l)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("code=%d", rr.Code)
	}
	rr2 := httptest.NewRecorder()
	h.ServeHTTP(rr2, req)
	if rr2.Code != http.StatusTooManyRequests {
		t.Fatalf("code=%d", rr2.Code)
	}
}
