package featureflag_test

import (
	"testing"

	"github.com/romanitalian/durapay/internal/featureflag"
)

func TestStaticStore(t *testing.T) {
	s := featureflag.NewStatic(true)
	if !s.Enabled("payments") {
		t.Fatal("expected default on")
	}
	s.Set("payments", false)
	if s.Enabled("payments") {
		t.Fatal("expected off")
	}
}
