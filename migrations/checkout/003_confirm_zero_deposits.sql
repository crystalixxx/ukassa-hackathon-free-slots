-- Earlier versions left accepted orders without a deposit waiting for payment.
WITH held AS (
    UPDATE booking.offers o SET status = 'confirmed'
    FROM booking.orders b
    WHERE b.id = o.booking_id AND b.offer_id = o.id AND o.status = 'held'
      AND b.status = 'AWAITING_PAYMENT' AND b.accepted_quote->>'deposit_minor' = '0'
    RETURNING o.booking_id
), confirmed AS (
    UPDATE booking.orders b SET status = 'CONFIRMED' FROM held
    WHERE b.id = held.booking_id
    RETURNING b.*
)
INSERT INTO booking.outbox (event_id, event)
SELECT 'zero-deposit:' || id, jsonb_build_object(
    'event_id', 'zero-deposit:' || id, 'type', 'BookingConfirmed',
    'studio_id', studio_id, 'guest_id', guest_id, 'aggregate_id', id, 'version', 2,
    'payload', jsonb_build_object('booking_id', id, 'offer_id', offer_id, 'status', status)
) FROM confirmed;
