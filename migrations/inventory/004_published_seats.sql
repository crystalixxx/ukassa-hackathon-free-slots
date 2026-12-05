ALTER TABLE booking.sessions ADD COLUMN published_seats integer NOT NULL DEFAULT 0
    CHECK (published_seats BETWEEN 0 AND capacity);
ALTER TABLE booking.original_bookings ADD COLUMN manual_guest_name text
    CHECK (length(trim(manual_guest_name)) BETWEEN 1 AND 160);

-- Preserve existing commitments and still-live quotes when upgrading a studio.
UPDATE booking.sessions s SET published_seats = totals.seats
FROM (
    SELECT session_id, sum(seats) AS seats FROM booking.offers
    WHERE status IN ('held','confirmed') OR (status='open' AND valid_until > statement_timestamp())
    GROUP BY session_id
) totals WHERE s.id=totals.session_id;

CREATE OR REPLACE VIEW booking.inventory_availability AS
SELECT s.id,
       s.published_seats - b.manual - o.occupied AS free,
       o.offered,
       s.capacity - b.original - s.published_seats AS publishable
FROM booking.sessions s
CROSS JOIN LATERAL (
    SELECT COALESCE(sum(seats) FILTER (WHERE manual_guest_name IS NULL), 0) AS original,
           COALESCE(sum(seats) FILTER (WHERE manual_guest_name IS NOT NULL), 0) AS manual
    FROM booking.original_bookings WHERE session_id=s.id AND NOT canceled
) b
CROSS JOIN LATERAL (
    SELECT COALESCE(sum(seats) FILTER (WHERE status IN ('held','confirmed')), 0) AS occupied,
           COALESCE(sum(seats) FILTER (WHERE status='open' AND valid_until > statement_timestamp()), 0) AS offered
    FROM booking.offers WHERE session_id=s.id
) o;
