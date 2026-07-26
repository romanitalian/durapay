//go:build e2e

package e2e_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"testing"
	"time"
)

func TestCreateAndGetOrder(t *testing.T) {
	base := os.Getenv("E2E_BASE_URL")
	if base == "" {
		base = "http://localhost:18080"
	}
	client := &http.Client{Timeout: 10 * time.Second}

	waitHealthy(t, client, base)

	body := map[string]any{
		"customer_id":  "e2e-customer",
		"amount_cents": 4200,
		"currency":     "USD",
		"email":        "e2e@example.com",
		"phone":        "+15551212",
		"device_token": "e2e-token",
	}
	raw, _ := json.Marshal(body)
	resp, err := client.Post(base+"/v1/orders", "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status=%d body=%s", resp.StatusCode, string(b))
	}
	var created struct {
		OrderID    string `json:"order_id"`
		WorkflowID string `json:"workflow_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if created.OrderID == "" {
		t.Fatal("empty order id")
	}

	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		gr, err := client.Get(base + "/v1/orders/" + created.OrderID)
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		var order struct {
			Status string `json:"status"`
		}
		_ = json.NewDecoder(gr.Body).Decode(&order)
		_ = gr.Body.Close()
		if order.Status == "completed" {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatal("order did not complete in time")
}

func waitHealthy(t *testing.T, client *http.Client, base string) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get(base + "/healthz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(time.Second)
	}
	t.Fatalf("api not healthy at %s", base)
}

func TestOpenAPIAvailable(t *testing.T) {
	base := os.Getenv("E2E_BASE_URL")
	if base == "" {
		base = "http://localhost:18080"
	}
	resp, err := http.Get(base + "/openapi.yaml")
	if err != nil {
		t.Fatalf("openapi: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	b, _ := io.ReadAll(resp.Body)
	if !bytes.Contains(b, []byte("openapi:")) {
		snippet := string(b)
		if len(snippet) > 40 {
			snippet = snippet[:40]
		}
		t.Fatalf("unexpected openapi body: %s", snippet)
	}
}
