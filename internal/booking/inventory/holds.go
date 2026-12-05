package inventory

import (
	"context"
	"database/sql"
	"errors"

	"freeslot.local/app/internal/platform"
)

// These errors are part of the Inventory/Checkout boundary.
var (
	ErrHoldsPending      = errors.New("inventory holds are not implemented")
	ErrOfferExpired      = errors.New("offer expired")
	ErrStaleVersion      = errors.New("offer version changed")
	ErrPlacesUnavailable = errors.New("not enough places")
	ErrOfferNotFound     = errors.New("offer not found for this guest")
)

// HoldOffer, ConfirmHold and ReleaseHold are the extension points for the SQL
// implementation. They must use the transaction opened by Checkout.
func (Inventory) HoldOffer(ctx context.Context, tx *sql.Tx, actor platform.Actor, offerID string, expectedVersion int, bookingID string) (Quote, error) {
	return Quote{}, ErrHoldsPending
}

func (Inventory) ConfirmHold(ctx context.Context, tx *sql.Tx, bookingID string) error {
	return ErrHoldsPending
}

func (Inventory) ReleaseHold(ctx context.Context, tx *sql.Tx, bookingID string) error {
	return ErrHoldsPending
}
