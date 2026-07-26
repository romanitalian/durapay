package circuitbreaker_test

import (
	"testing"
	"time"

	"github.com/romanitalian/durapay/internal/circuitbreaker"
)

func TestBreakerOpens(t *testing.T) {
	b := circuitbreaker.New(2, 50*time.Millisecond)
	if !b.Allow() {
		t.Fatal("should allow")
	}
	b.Failure()
	b.Failure()
	if b.Allow() {
		t.Fatal("should be open")
	}
	time.Sleep(60 * time.Millisecond)
	if !b.Allow() {
		t.Fatal("should allow after cooldown")
	}
}
