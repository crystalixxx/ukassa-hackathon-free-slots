package checkout

import (
	"context"
	"database/sql"

	"freeslot.local/app/internal/booking/inventory"
	"freeslot.local/app/internal/platform"
)

// InventoryPort is the Checkout dependency for reserving, confirming and releasing seats.
// HoldOffer verifies ownership, expiry, version, queue and capacity before returning the quote.
// All calls use the caller's transaction. Implementations must never commit it.
type InventoryPort interface {
	HoldOffer(ctx context.Context, tx *sql.Tx, actor platform.Actor, offerID string, expectedVersion int, bookingID string) (inventory.Quote, error)
	ConfirmHold(ctx context.Context, tx *sql.Tx, bookingID string) error
	ReleaseHold(ctx context.Context, tx *sql.Tx, bookingID string) error
}
