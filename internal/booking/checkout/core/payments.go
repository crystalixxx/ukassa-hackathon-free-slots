package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"freeslot.local/app/contracts"
)

// ErrBeforeDispatch means the provider can prove create_invoice was never sent.
var ErrBeforeDispatch = errors.New("invoice request was not dispatched")

func (s *Service) Issue(ctx context.Context, actor Actor, id string) (contracts.Booking, error) {
	o, err := s.getScoped(ctx, actor, id)
	if err != nil {
		return contracts.Booking{}, err
	}
	if o.Status != AwaitingPayment || o.InvoiceStatus != "" {
		return o.view(), nil
	}
	_, err = s.db.ExecContext(ctx, `UPDATE booking.checkout_invoices
		SET status='ISSUING', due_at=now() WHERE booking_id=$1 AND status IS NULL`, id)
	if err != nil {
		return contracts.Booking{}, err
	}
	return s.Get(ctx, actor, id)
}

func (s *Service) Check(ctx context.Context, actor Actor, id string) (contracts.Booking, error) {
	o, err := s.getScoped(ctx, actor, id)
	if err != nil {
		return contracts.Booking{}, err
	}
	if o.Status == AwaitingPayment && o.invoiceID.Valid {
		if err := s.verify(ctx, o); err != nil {
			return contracts.Booking{}, err
		}
	}
	return s.Get(ctx, actor, id)
}

func (s *Service) lockOrder(ctx context.Context, tx *sql.Tx, id string) (order, error) {
	return readOrder(tx.QueryRowContext(ctx, selectOrder+` WHERE o.id=$1 FOR UPDATE OF o,i`, id))
}

// RunDue runs a bounded batch. It can be called from multiple workers.
// Network calls are made after the transaction that claims the work.
func (s *Service) RunDue(ctx context.Context, limit int) error {
	rows, err := s.db.QueryContext(ctx, `SELECT booking_id FROM booking.checkout_invoices
		WHERE due_at <= now() ORDER BY due_at,booking_id LIMIT $1`, limit)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	var failures []error
	for _, id := range ids {
		if ctx.Err() != nil {
			return errors.Join(append(failures, ctx.Err())...)
		}
		if err := s.processDue(ctx, id); err != nil {
			failures = append(failures, fmt.Errorf("checkout booking %s: %w", id, err))
		}
	}
	return errors.Join(failures...)
}

func (s *Service) processDue(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	o, err := s.lockOrder(ctx, tx, id)
	if err != nil {
		return err
	}
	var due bool
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(due_at <= clock_timestamp(), false)
		FROM booking.checkout_invoices WHERE booking_id=$1`, id).Scan(&due); err != nil {
		return err
	}
	if !due || o.Status != AwaitingPayment {
		return nil
	}

	now := time.Now().UTC()
	switch {
	case o.invoiceID.Valid:
		if _, err := tx.ExecContext(ctx, `UPDATE booking.checkout_invoices SET due_at=$2 WHERE booking_id=$1`,
			id, now.Add(s.config.CallTimeout+s.config.PollInterval)); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		return s.verify(ctx, o)
	case o.dispatched.Valid:
		if err := s.scheduleReview(ctx, tx, o); err != nil {
			return err
		}
		return tx.Commit()
	case !now.Before(o.HoldUntil):
		if err := s.finish(ctx, tx, o, nil, "hold_expired"); err != nil {
			return err
		}
		return tx.Commit()
	case o.InvoiceStatus == InvoiceIssuing:
		if _, err := tx.ExecContext(ctx, `UPDATE booking.checkout_invoices
			SET issue_started_at=$2, due_at=$3 WHERE booking_id=$1`, id, now,
			now.Add(s.config.CallTimeout+s.config.PollInterval)); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		return s.createInvoice(ctx, o)
	default:
		return fmt.Errorf("invalid due invoice state %q", o.InvoiceStatus)
	}
}

func (s *Service) createInvoice(ctx context.Context, o order) error {
	provider := s.config.Providers[o.store]
	var invoice Invoice
	err := ErrBeforeDispatch
	if provider != nil {
		callCtx, cancel := context.WithTimeout(ctx, s.config.CallTimeout)
		invoice, err = provider.CreateInvoice(callCtx, InvoiceRequest{
			BookingID: o.ID, Quote: o.Quote, ExpiresAt: o.HoldUntil,
		})
		cancel()
	}

	// Record a completed network attempt even if shutdown canceled the worker.
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	saveErr := s.recordInvoice(saveCtx, o.ID, invoice, err)
	if saveErr != nil {
		return saveErr
	}
	return err
}

func (s *Service) recordInvoice(ctx context.Context, id string, invoice Invoice, callErr error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	o, err := s.lockOrder(ctx, tx, id)
	if err != nil {
		return err
	}
	if o.Status != AwaitingPayment || !o.dispatched.Valid || o.invoiceID.Valid {
		return nil
	}
	switch {
	case errors.Is(callErr, ErrBeforeDispatch):
		if _, err := tx.ExecContext(ctx, `UPDATE booking.checkout_invoices SET status='ISSUING',
			issue_started_at=NULL, due_at=$2 WHERE booking_id=$1`,
			o.ID, minTime(o.HoldUntil, time.Now().Add(s.config.PollInterval))); err != nil {
			return err
		}
	case callErr != nil || invoice.ID == "":
		if err := s.scheduleReview(ctx, tx, o); err != nil {
			return err
		}
	default:
		o.invoiceID = sql.NullString{String: invoice.ID, Valid: true}
		o.InvoiceStatus, o.invoiceURL = InvoiceReview, ""
		if invoice.State == InvoicePending && invoice.Payment == nil &&
			amountMatches(o, invoice.AmountMinor, invoice.Currency) && safePaymentURL(invoice.URL) {
			o.InvoiceStatus, o.invoiceURL = InvoicePending, invoice.URL
		}
		if _, err := tx.ExecContext(ctx, `UPDATE booking.checkout_invoices
			SET invoice_id=$2, payment_url=$3, status=$4, due_at=now() WHERE booking_id=$1`,
			o.ID, invoice.ID, o.invoiceURL, o.InvoiceStatus); err != nil {
			return err
		}
		if o.InvoiceStatus == InvoicePending {
			if err := s.bump(ctx, tx, &o); err != nil {
				return err
			}
			if err := s.append(ctx, tx, o, "InvoiceReady"); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func amountMatches(o order, minor int64, currency string) bool {
	return minor == o.Quote.DepositMinor && currency == o.Quote.Currency
}

func safePaymentURL(value string) bool {
	if strings.ContainsAny(value, "\r\n\\") {
		return false
	}
	u, err := url.Parse(value)
	if err != nil || u.User != nil {
		return false
	}
	// The relative URL is used by the local demo provider.
	return (u.Scheme == "https" && u.Hostname() != "") ||
		(u.Scheme == "" && u.Host == "" && strings.HasPrefix(value, "/demo/pay/"))
}

func (s *Service) verify(ctx context.Context, o order) error {
	provider := s.config.Providers[o.store]
	var invoice Invoice
	err := ErrPaymentService
	if provider != nil {
		callCtx, cancel := context.WithTimeout(ctx, s.config.CallTimeout)
		invoice, err = provider.CheckInvoice(callCtx, o.invoiceID.String)
		cancel()
	}
	return s.applyVerification(ctx, o, invoice, err)
}

func (s *Service) applyVerification(ctx context.Context, checked order, invoice Invoice, checkErr error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	o, err := s.lockOrder(ctx, tx, checked.ID)
	if err != nil {
		return err
	}
	if o.Status != AwaitingPayment || o.invoiceID != checked.invoiceID {
		return nil
	}
	switch {
	case checkErr != nil || invoice.ID != o.invoiceID.String || !amountMatches(o, invoice.AmountMinor, invoice.Currency):
		err = s.scheduleReview(ctx, tx, o)
	case invoice.State == InvoicePaid && invoice.Payment != nil &&
		invoice.Payment.Succeeded && invoice.Payment.ID != "" &&
		amountMatches(o, invoice.Payment.AmountMinor, invoice.Payment.Currency):
		err = s.finish(ctx, tx, o, invoice.Payment, "")
	case invoice.State == InvoiceCanceled && invoice.Payment == nil:
		err = s.finish(ctx, tx, o, nil, "invoice_canceled")
	case invoice.State == InvoicePending && invoice.Payment == nil && time.Now().Before(o.HoldUntil):
		err = s.keepPending(ctx, tx, o, invoice.URL)
	default:
		err = s.scheduleReview(ctx, tx, o)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) keepPending(ctx context.Context, tx *sql.Tx, o order, paymentURL string) error {
	if !safePaymentURL(paymentURL) {
		paymentURL = o.invoiceURL
	}
	if paymentURL == "" {
		return s.scheduleReview(ctx, tx, o)
	}
	_, err := tx.ExecContext(ctx, `UPDATE booking.checkout_invoices
		SET payment_url=$2, status='PENDING', due_at=$3 WHERE booking_id=$1`,
		o.ID, paymentURL, minTime(o.HoldUntil, time.Now().Add(s.config.PollInterval)))
	if err != nil || o.invoiceURL == paymentURL {
		return err
	}
	o.InvoiceStatus, o.invoiceURL = InvoicePending, paymentURL
	if err := s.bump(ctx, tx, &o); err != nil {
		return err
	}
	return s.append(ctx, tx, o, "InvoiceReady")
}

func (s *Service) scheduleReview(ctx context.Context, tx *sql.Tx, o order) error {
	var nextCheck *time.Time
	if o.invoiceID.Valid {
		next := time.Now().Add(s.config.PollInterval)
		nextCheck = &next
	}
	_, err := tx.ExecContext(ctx, `UPDATE booking.checkout_invoices SET status='REVIEW', due_at=$2
		WHERE booking_id=$1`, o.ID, nextCheck)
	return err
}

func (s *Service) finish(ctx context.Context, tx *sql.Tx, o order, payment *Payment, reason string) error {
	invoiceState, bookingState := InvoiceCanceled, Canceled
	var paymentID *string
	if payment == nil {
		if err := s.inventory.ReleaseHold(ctx, tx, o.ID); err != nil {
			return err
		}
	} else {
		if err := s.inventory.ConfirmHold(ctx, tx, o.ID); err != nil {
			return err
		}
		invoiceState, bookingState = InvoicePaid, Confirmed
		paymentID = &payment.ID
	}
	if _, err := tx.ExecContext(ctx, `UPDATE booking.checkout_invoices
		SET status=$2, payment_id=$3, due_at=NULL WHERE booking_id=$1`,
		o.ID, invoiceState, paymentID); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `UPDATE booking.checkout_orders SET status=$2, reason=$3,
		confirmed_at=CASE WHEN $2='CONFIRMED' THEN now() END, version=version+1
		WHERE id=$1 RETURNING version`, o.ID, bookingState, reason).Scan(&o.version); err != nil {
		return err
	}
	o.Status, o.InvoiceStatus, o.Reason = bookingState, invoiceState, reason
	if payment != nil {
		return s.append(ctx, tx, o, "BookingConfirmed")
	}
	return nil
}

func (s *Service) bump(ctx context.Context, tx *sql.Tx, o *order) error {
	return tx.QueryRowContext(ctx, `UPDATE booking.checkout_orders SET version=version+1
		WHERE id=$1 RETURNING version`, o.ID).Scan(&o.version)
}
