package yookassa

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"freeslot.local/app/internal/platform"

	checkout "freeslot.local/app/internal/booking/checkout/core"
)

const HackathonEndpoint = "https://mcp.yookassa.ru/hackathon"

type Config struct {
	Endpoint  string
	Token     string
	GatewayID string
	Receipt   func(context.Context, checkout.InvoiceRequest) (any, error)
}

type Client struct {
	config Config
	http   *http.Client
	mcp    *mcp.Client
}

func New(config Config) (*Client, error) {
	if config.Endpoint == "" {
		config.Endpoint = HackathonEndpoint
	}
	u, err := url.Parse(config.Endpoint)
	if err != nil || u.Host == "" || u.User != nil ||
		(u.Scheme != "https" && !(u.Scheme == "http" && u.Hostname() == "127.0.0.1")) {
		return nil, errors.New("invalid YooKassa MCP endpoint")
	}
	if strings.TrimSpace(config.Token) == "" || strings.ContainsAny(config.Token, "\r\n") ||
		strings.ContainsAny(config.GatewayID, "\r\n") {
		return nil, errors.New("invalid YooKassa credentials")
	}
	return &Client{
		config: config,
		mcp:    mcp.NewClient(&mcp.Implementation{Name: "FreeSlot Checkout", Version: "1.0.0"}, nil),
		http: &http.Client{
			Transport:     authenticatedTransport{token: config.Token, gatewayID: config.GatewayID},
			Timeout:       20 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

type authenticatedTransport struct {
	token     string
	gatewayID string
}

func (t authenticatedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	out := req.Clone(req.Context())
	out.Header.Set("Authorization", "Bearer "+t.token)
	if t.gatewayID != "" {
		out.Header.Set("Mcp-Param-Gateway-Id", t.gatewayID)
	}
	return http.DefaultTransport.RoundTrip(out)
}

func (c *Client) connect(ctx context.Context) (*mcp.ClientSession, error) {
	session, err := c.mcp.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: c.config.Endpoint, HTTPClient: c.http,
	}, nil)
	if err != nil {
		return nil, errors.New("YooKassa MCP connection failed")
	}
	return session, nil
}

// Probe reads the shop's live tool list without creating an invoice.
func (c *Client) Probe(ctx context.Context) error {
	session, err := c.connect(ctx)
	if err != nil {
		return err
	}
	defer session.Close()
	required := map[string]bool{"create_invoice": false, "get_invoice": false, "get_payment": false}
	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			return errors.New("YooKassa MCP tools/list failed")
		}
		if _, ok := required[tool.Name]; ok {
			required[tool.Name] = true
		}
	}
	for name, present := range required {
		if !present {
			return fmt.Errorf("YooKassa MCP tools/list did not return %s", name)
		}
	}
	return nil
}

type amount struct {
	Value    string `json:"value"`
	Currency string `json:"currency"`
}

type cartItem struct {
	Description string `json:"description"`
	Price       amount `json:"price"`
	Quantity    int    `json:"quantity"`
}

const invoicePrefix = "FreeSlot: "

type invoiceReply struct {
	Description    string `json:"description"`
	ID             string `json:"id"`
	Status         string `json:"status"`
	Amount         amount `json:"amount"`
	URL            string `json:"url"`
	PaymentDetails *struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	} `json:"payment_details"`
}

type paymentReply struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Amount amount `json:"amount"`
}

func money(minor int64, currency string) amount {
	return amount{Value: fmt.Sprintf("%d.%02d", minor/100, minor%100), Currency: currency}
}

func createCart(req checkout.InvoiceRequest) []cartItem {
	q := req.Quote
	qty := int64(q.PartySize)
	description := "Предоплата за занятие"
	if qty < 2 || qty > q.DepositMinor {
		return []cartItem{{Description: description, Price: money(q.DepositMinor, q.Currency), Quantity: 1}}
	}
	base, remainder := q.DepositMinor/qty, q.DepositMinor%qty
	cart := []cartItem{{Description: description, Price: money(base, q.Currency), Quantity: int(qty - remainder)}}
	if remainder > 0 {
		cart = append(cart, cartItem{Description: description, Price: money(base+1, q.Currency), Quantity: int(remainder)})
	}
	return cart
}

func (c *Client) CreateInvoice(ctx context.Context, req checkout.InvoiceRequest) (checkout.Invoice, error) {
	args := map[string]any{
		"amount":      money(req.Quote.DepositMinor, req.Quote.Currency),
		"expires_at":  req.ExpiresAt.UTC().Format("2006-01-02T15:04:05.000Z"),
		"cart":        createCart(req),
		"description": invoicePrefix + req.BookingID,
	}
	if c.config.Receipt != nil {
		receipt, err := c.config.Receipt(ctx, req)
		if err != nil {
			return checkout.Invoice{}, fmt.Errorf("%w: receipt configuration failed", checkout.ErrBeforeDispatch)
		}
		args["receipt"] = receipt
	}

	session, err := c.connect(ctx)
	if err != nil {
		return checkout.Invoice{}, fmt.Errorf("%w: %w", checkout.ErrBeforeDispatch, err)
	}
	defer session.Close()
	if err := ctx.Err(); err != nil {
		return checkout.Invoice{}, fmt.Errorf("%w: %w", checkout.ErrBeforeDispatch, err)
	}
	var reply invoiceReply
	if err := call(ctx, session, "create_invoice", args, &reply); err != nil {
		return checkout.Invoice{}, err
	}
	return reply.invoice()
}

func (c *Client) CheckInvoice(ctx context.Context, invoiceID string) (checkout.Invoice, error) {
	session, err := c.connect(ctx)
	if err != nil {
		return checkout.Invoice{}, err
	}
	defer session.Close()

	var reply invoiceReply
	if err := call(ctx, session, "get_invoice", map[string]string{"id": invoiceID}, &reply); err != nil {
		return checkout.Invoice{}, err
	}
	invoice, err := reply.invoice()
	if err != nil {
		return checkout.Invoice{}, err
	}
	if invoice.ID != invoiceID || reply.PaymentDetails == nil || reply.PaymentDetails.ID == "" {
		return invoice, nil
	}
	expected := map[string]string{checkout.InvoicePaid: "succeeded", checkout.InvoiceCanceled: "canceled"}
	if status, ok := expected[invoice.State]; !ok || reply.PaymentDetails.Status != status {
		return invoice, nil
	}

	var payment paymentReply
	if err := call(ctx, session, "get_payment", map[string]string{"id": reply.PaymentDetails.ID}, &payment); err != nil {
		return checkout.Invoice{}, err
	}
	minor, err := parseMinor(payment.Amount.Value)
	if err != nil || payment.ID != reply.PaymentDetails.ID {
		return checkout.Invoice{}, errors.New("YooKassa returned inconsistent payment details")
	}
	invoice.Payment = &checkout.Payment{ID: payment.ID, AmountMinor: minor,
		Currency: payment.Amount.Currency, Succeeded: payment.Status == "succeeded", Canceled: payment.Status == "canceled"}
	return invoice, nil
}

func (r invoiceReply) invoice() (checkout.Invoice, error) {
	minor, err := parseMinor(r.Amount.Value)
	if err != nil || r.ID == "" {
		return checkout.Invoice{}, errors.New("YooKassa returned incomplete invoice details")
	}
	state := checkout.InvoiceReview
	switch r.Status {
	case "pending":
		state = checkout.InvoicePending
	case "succeeded":
		state = checkout.InvoicePaid
	case "canceled":
		state = checkout.InvoiceCanceled
	}
	link := ""
	if u, err := url.Parse(r.URL); err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil {
		link = r.URL
	}
	invoice := checkout.Invoice{ID: r.ID, State: state, URL: link, AmountMinor: minor, Currency: r.Amount.Currency}
	if bookingID, ok := strings.CutPrefix(r.Description, invoicePrefix); ok {
		invoice.BookingID = bookingID
	}
	// A canceled invoice accompanied by contradictory payment details requires review.
	if r.PaymentDetails != nil {
		invoice.Payment = &checkout.Payment{ID: r.PaymentDetails.ID}
	}
	return invoice, nil
}

func parseMinor(raw string) (int64, error) {
	whole, fraction, hasFraction := strings.Cut(raw, ".")
	if whole == "" || (hasFraction && (len(fraction) == 0 || len(fraction) > 2)) {
		return 0, errors.New("invalid YooKassa amount")
	}
	for _, digit := range whole + fraction {
		if digit < '0' || digit > '9' {
			return 0, errors.New("invalid YooKassa amount")
		}
	}
	return strconv.ParseInt(whole+fraction+strings.Repeat("0", 2-len(fraction)), 10, 64)
}

func call(ctx context.Context, session *mcp.ClientSession, name string, args, decoded any) (resultErr error) {
	started := time.Now()
	defer func() { platform.Observe("mcp_"+name, started, resultErr) }()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil || result == nil || result.IsError {
		slog.Warn("YooKassa MCP tool call failed", "tool", name)
		return fmt.Errorf("YooKassa MCP %s failed", name)
	}
	slog.Info("YooKassa MCP tool call", "tool", name)
	if result.StructuredContent != nil {
		raw, err := json.Marshal(result.StructuredContent)
		if err != nil {
			return err
		}
		return json.Unmarshal(raw, decoded)
	}
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok && json.Valid([]byte(text.Text)) {
			return json.Unmarshal([]byte(text.Text), decoded)
		}
	}
	return fmt.Errorf("YooKassa MCP %s returned no JSON result", name)
}

var _ checkout.PaymentProvider = (*Client)(nil)
