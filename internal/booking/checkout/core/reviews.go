package core

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"freeslot.local/app/contracts"
	"github.com/lib/pq"
)

// A review is scoped by the administrator's authenticated studio session.
type PaymentReview struct {
	BookingID   string `json:"booking_id"`
	GuestID     string `json:"guest_id"`
	SessionID   string `json:"session_id"`
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
	InvoiceID   string `json:"invoice_id,omitempty"`
}

func (s *Service) Reviews(ctx context.Context, studio string) ([]PaymentReview, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT o.id,o.guest_id,o.quote->>'activity',(o.quote->>'deposit_minor')::bigint,o.quote->>'currency',COALESCE(i.invoice_id,'')
 FROM booking.checkout_orders o JOIN booking.checkout_invoices i ON i.booking_id=o.id
 WHERE o.studio_id=$1 AND o.status='AWAITING_PAYMENT' AND (i.status='REVIEW' OR
   (i.invoice_id IS NOT NULL AND (o.store_id<>$2 OR o.hold_until<=now())))
 ORDER BY o.hold_until,o.id`, studio, s.config.StudioStores[studio])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	reviews := []PaymentReview{}
	for rows.Next() {
		var r PaymentReview
		if err := rows.Scan(&r.BookingID, &r.GuestID, &r.SessionID, &r.AmountMinor, &r.Currency, &r.InvoiceID); err != nil {
			return nil, err
		}
		reviews = append(reviews, r)
	}
	return reviews, rows.Err()
}

func (s *Service) Reconcile(ctx context.Context, studio, id, invoiceID string) (contracts.Booking, error) {
	if strings.TrimSpace(invoiceID) != invoiceID || invoiceID == "" || len(invoiceID) > 200 {
		return contracts.Booking{}, ErrInvalidCommand
	}
	o, err := readOrder(s.db.QueryRowContext(ctx, selectOrder+` WHERE o.id=$1 AND o.studio_id=$2`, id, studio))
	if err != nil {
		return contracts.Booking{}, err
	}
	if err := canReconcile(o, invoiceID); err != nil {
		return contracts.Booking{}, err
	}
	if o.Status != AwaitingPayment {
		return o.view(), nil
	}
	store := s.config.StudioStores[studio]
	provider := s.config.Providers[store]
	if provider == nil || (!o.invoiceID.Valid && o.store != store && o.store != "yookassa-hackathon") {
		// With no recorded invoice ID, a changed shop cannot prove that the
		// supplied invoice is the one issued by the original merchant.
		return contracts.Booking{}, ErrPaymentService
	}
	callCtx, cancel := context.WithTimeout(ctx, s.config.CallTimeout)
	invoice, err := provider.CheckInvoice(callCtx, invoiceID)
	cancel()
	if err != nil {
		return contracts.Booking{}, ErrPaymentService
	}
	if invoice.ID != invoiceID || invoice.BookingID != o.ID || !amountMatches(o, invoice.AmountMinor, invoice.Currency) {
		return contracts.Booking{}, ErrInvoiceMismatch
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return contracts.Booking{}, err
	}
	defer tx.Rollback()
	o, err = s.lockOrder(ctx, tx, id)
	if err != nil {
		return contracts.Booking{}, err
	}
	if err := canReconcile(o, invoiceID); err != nil {
		return contracts.Booking{}, err
	}
	if o.Status == AwaitingPayment {
		if err = bindVerifiedStore(ctx, tx, o, store); err != nil {
			return contracts.Booking{}, err
		}
		if !o.invoiceID.Valid {
			_, err = tx.ExecContext(ctx, "UPDATE booking.checkout_invoices SET invoice_id=$2 WHERE booking_id=$1", id, invoiceID)
			if err != nil {
				return contracts.Booking{}, invoiceConflict(err)
			}
			o.invoiceID = sql.NullString{String: invoiceID, Valid: true}
		}
		if err = s.applyInvoice(ctx, tx, o, invoice, nil); err != nil {
			return contracts.Booking{}, invoiceConflict(err)
		}
	}
	if err = tx.Commit(); err != nil {
		return contracts.Booking{}, err
	}
	return s.Get(ctx, o.actor, id)
}

func canReconcile(o order, id string) error {
	if o.invoiceID.Valid {
		if o.invoiceID.String != id {
			return ErrInvoiceMismatch
		}
		return nil
	}
	if o.Status != AwaitingPayment || !o.dispatched.Valid || o.InvoiceStatus != InvoiceReview {
		return ErrInvoiceMismatch
	}
	return nil
}

func bindVerifiedStore(ctx context.Context, tx *sql.Tx, o order, store string) error {
	if o.store == store {
		return nil
	}
	_, err := tx.ExecContext(ctx, "UPDATE booking.checkout_orders SET store_id=$2 WHERE id=$1", o.ID, store)
	return invoiceConflict(err)
}

func invoiceConflict(err error) error {
	var conflict *pq.Error
	if errors.As(err, &conflict) && conflict.Code == "23505" {
		return ErrInvoiceMismatch
	}
	return err
}
