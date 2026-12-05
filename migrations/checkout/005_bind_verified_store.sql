-- A successful lookup in the studio's current shop can establish ownership
-- of a legacy invoice or reconnect it after a credential rotation.
ALTER TABLE booking.checkout_invoices
    DROP CONSTRAINT checkout_invoices_booking_id_store_id_fkey,
    ADD FOREIGN KEY (booking_id, store_id) REFERENCES booking.checkout_orders(id, store_id)
        ON UPDATE CASCADE;

-- Older orders all shared the same store string. Verify their provider-issued
-- booking reference before making an existing payment link visible again.
UPDATE booking.checkout_invoices i SET status='REVIEW', due_at=now()
FROM booking.checkout_orders o
WHERE o.id=i.booking_id AND o.status='AWAITING_PAYMENT'
  AND o.store_id='yookassa-hackathon' AND i.invoice_id IS NOT NULL;
