package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"time"

	"freeslot.local/app/contracts"
)

const (
	AwaitingPayment = "AWAITING_PAYMENT"
	Confirmed       = "CONFIRMED"
	Canceled        = "CANCELED"

	InvoiceIssuing  = "ISSUING"
	InvoicePending  = "PENDING"
	InvoicePaid     = "PAID"
	InvoiceCanceled = "CANCELED"
	InvoiceReview   = "REVIEW"
)

var (
	ErrInvalidCommand  = errors.New("invalid_command")
	ErrCommandConflict = errors.New("command_conflict")
	ErrOfferExpired    = errors.New("offer_expired")
	ErrOfferVersion    = errors.New("offer_version_changed")
	ErrNoSeats         = errors.New("no_seats")
	ErrInvoiceMismatch = errors.New("invoice_mismatch")
	ErrNotFound        = errors.New("not_found")
	ErrPaymentService  = errors.New("payment_unavailable")
)

type Actor struct {
	StudioID string
	GuestID  string
}

type InventoryPort interface {
	HoldOffer(ctx context.Context, tx *sql.Tx, actor Actor, offerID string, expectedVersion int, bookingID string) (contracts.Quote, error)
	ConfirmHold(ctx context.Context, tx *sql.Tx, bookingID string) error
	// ReleaseHold also makes the released inventory eligible for a new match.
	ReleaseHold(ctx context.Context, tx *sql.Tx, bookingID string) error
}

type Outbox interface {
	Append(ctx context.Context, tx *sql.Tx, event contracts.Event) error
}

type PaymentProvider interface {
	CreateInvoice(ctx context.Context, request InvoiceRequest) (Invoice, error)
	CheckInvoice(ctx context.Context, invoiceID string) (Invoice, error)
}

type InvoiceRequest struct {
	BookingID string
	Quote     contracts.Quote
	ExpiresAt time.Time
}

type Invoice struct {
	BookingID   string
	ID          string
	State       string
	AmountMinor int64
	Currency    string
	URL         string
	Payment     *Payment
}

type Payment struct {
	ID          string
	AmountMinor int64
	Currency    string
	Succeeded   bool
	Canceled    bool
}

// StudioStores assigns each studio a store profile. A profile identifies one
// authenticated shop (and gateway, if configured) for the life of its orders.
type Config struct {
	StudioStores map[string]string
	Providers    map[string]PaymentProvider
	HoldDuration time.Duration
	PollInterval time.Duration
	CallTimeout  time.Duration
}

type Service struct {
	db            *sql.DB
	inventory     InventoryPort
	outbox        Outbox
	config        Config
	storeBindings string
}

func New(db *sql.DB, inventory InventoryPort, outbox Outbox, config Config) (*Service, error) {
	if db == nil || inventory == nil || outbox == nil {
		return nil, errors.New("checkout needs a database, inventory and outbox")
	}
	if config.HoldDuration <= 0 || config.HoldDuration > 30*24*time.Hour ||
		config.PollInterval <= 0 || config.CallTimeout <= 0 {
		return nil, errors.New("invalid checkout timing")
	}
	for studio, store := range config.StudioStores {
		if studio == "" || store == "" || config.Providers[store] == nil {
			return nil, fmt.Errorf("invalid store profile for studio %q", studio)
		}
	}
	config.StudioStores = maps.Clone(config.StudioStores)
	config.Providers = maps.Clone(config.Providers)
	bindings, err := json.Marshal(config.StudioStores)
	if err != nil {
		return nil, err
	}
	return &Service{db: db, inventory: inventory, outbox: outbox, config: config, storeBindings: string(bindings)}, nil
}

func (a Actor) valid() bool { return a.StudioID != "" && a.GuestID != "" }

// TracksStudio reports whether this studio has a configured payment provider.
func (s *Service) TracksStudio(studio string) bool { return s.config.StudioStores[studio] != "" }
