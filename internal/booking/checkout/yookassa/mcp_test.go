package yookassa

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	"freeslot.local/app/contracts"
	checkout "freeslot.local/app/internal/booking/checkout/core"
)

func TestMCPInvoiceContract(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" || r.Header.Get("Mcp-Param-Gateway-Id") != "gateway" {
			t.Error("missing shop credentials")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Version   string          `json:"protocolVersion"`
				Tool      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{
				"protocolVersion": req.Params.Version, "capabilities": map[string]any{"tools": map[string]any{}},
				"serverInfo": map[string]string{"name": "test-provider", "version": "1"},
			}
		case "tools/list":
			var list []map[string]any
			for _, name := range []string{"create_invoice", "get_invoice", "get_payment"} {
				list = append(list, map[string]any{"name": name, "inputSchema": map[string]string{"type": "object"}})
			}
			result = map[string]any{"tools": list}
		case "tools/call":
			mu.Lock()
			calls = append(calls, req.Params.Tool)
			mu.Unlock()
			var data string
			switch req.Params.Tool {
			case "create_invoice":
				var args struct {
					Amount      amount     `json:"amount"`
					Description string     `json:"description"`
					Expiry      string     `json:"expires_at"`
					Cart        []cartItem `json:"cart"`
				}
				if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
					t.Error(err)
				}
				if args.Description != "FreeSlot: booking-1" || args.Amount != (amount{"1000.00", "RUB"}) || len(args.Cart) != 1 ||
					args.Cart[0].Quantity != 2 || args.Cart[0].Price.Value != "500.00" ||
					args.Expiry != "2026-12-05T10:00:00.000Z" {
					t.Errorf("incorrect invoice arguments: %+v", args)
				}
				data = `{"id":"invoice-1","status":"pending","url":"https://example.test/pay","amount":{"value":"1000.00","currency":"RUB"}}`
			case "get_invoice":
				if string(req.Params.Arguments) != `{"id":"invoice-1"}` {
					t.Errorf("wrong invoice ID: %s", req.Params.Arguments)
				}
				data = `{"id":"invoice-1","status":"succeeded","description":"FreeSlot: booking-1","amount":{"value":"1000.00","currency":"RUB"},"payment_details":{"id":"payment-1","status":"succeeded"}}`
			case "get_payment":
				if string(req.Params.Arguments) != `{"id":"payment-1"}` {
					t.Errorf("wrong payment ID: %s", req.Params.Arguments)
				}
				data = `{"id":"payment-1","status":"succeeded","amount":{"value":"1000.00","currency":"RUB"}}`
			default:
				t.Errorf("unexpected tool: %s", req.Params.Tool)
			}
			result = map[string]any{"content": []map[string]string{{"type": "text", "text": data}}}
		default:
			t.Errorf("unexpected method: %s", req.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()

	c, err := New(Config{Endpoint: server.URL, Token: "test-token", GatewayID: "gateway"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Probe(ctx); err != nil {
		t.Fatal(err)
	}

	req := checkout.InvoiceRequest{
		BookingID: "booking-1", Quote: contracts.Quote{DepositMinor: 100000, Currency: "RUB", PartySize: 2},
		ExpiresAt: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC),
	}
	invoice, err := c.CreateInvoice(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if invoice.ID != "invoice-1" || invoice.State != checkout.InvoicePending || invoice.URL != "https://example.test/pay" {
		t.Fatalf("unexpected invoice: %+v", invoice)
	}
	checked, err := c.CheckInvoice(ctx, invoice.ID)
	if err != nil {
		t.Fatal(err)
	}
	if checked.BookingID != "booking-1" || checked.State != checkout.InvoicePaid || checked.Payment == nil || !checked.Payment.Succeeded ||
		checked.Payment.ID != "payment-1" || checked.Payment.AmountMinor != 100000 {
		t.Fatalf("expected verified payment: %+v", checked)
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(calls, []string{"create_invoice", "get_invoice", "get_payment"}) {
		t.Fatalf("unexpected MCP calls: %v", calls)
	}
}
