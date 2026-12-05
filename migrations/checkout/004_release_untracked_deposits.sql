-- An earlier checkout could hold seats without ever scheduling a payment.
-- Preserve the order and command history. A stale offer allows matching the
-- same request and session again after the shop has been connected.
WITH canceled AS (
    UPDATE booking.orders b SET status = 'CANCELED'
    FROM booking.offers o
    WHERE b.id = o.booking_id AND b.offer_id = o.id AND o.status = 'held'
      AND b.status = 'AWAITING_PAYMENT' AND b.received_deposit_minor = 0
      AND (b.accepted_quote->>'deposit_minor')::bigint = o.deposit_minor AND o.deposit_minor > 0
      AND NOT EXISTS (SELECT FROM booking.checkout_orders c WHERE c.id = b.id)
    RETURNING b.offer_id
)
UPDATE booking.offers o SET status = 'stale', booking_id = NULL
FROM canceled WHERE o.id = canceled.offer_id;
