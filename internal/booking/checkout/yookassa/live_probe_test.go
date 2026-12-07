package yookassa

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestLiveMCPProbe only initializes MCP and reads tools/list.
// It never creates an invoice or calls a payment tool.
func TestLiveMCPProbe(t *testing.T) {
	if os.Getenv("RUN_MCP_PROBE") != "1" {
		t.Skip("set RUN_MCP_PROBE=1 for the read-only live probe")
	}
	client, err := New(Config{
		Token: os.Getenv("YOOKASSA_MCP_TOKEN"),
		GatewayID: os.Getenv("YOOKASSA_MCP_GATEWAY_ID"),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	start := time.Now()
	if err := client.Probe(ctx); err != nil {
		t.Fatal(err)
	}
	t.Logf("Live MCP tools/list OK: create_invoice, get_invoice, get_payment; elapsed=%s", time.Since(start))
}
