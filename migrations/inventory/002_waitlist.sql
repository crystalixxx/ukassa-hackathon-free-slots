CREATE TABLE booking.inventory_studios (
    id text PRIMARY KEY,
    timezone text NOT NULL
);
CREATE TABLE booking.services (
    studio_id text NOT NULL REFERENCES booking.inventory_studios,
    id text NOT NULL,
    PRIMARY KEY (studio_id, id)
);
-- Sessions without catalogue terms remain visible to the studio during upgrades.
ALTER TABLE booking.sessions
    ADD COLUMN service_id text,
    ADD COLUMN price_per_seat integer,
    ADD COLUMN deposit_per_seat integer,
    ADD FOREIGN KEY (studio_id, service_id) REFERENCES booking.services,
    ADD CHECK ((service_id IS NULL AND price_per_seat IS NULL AND deposit_per_seat IS NULL)
        OR (service_id IS NOT NULL AND price_per_seat IS NOT NULL AND deposit_per_seat IS NOT NULL
            AND deposit_per_seat BETWEEN 0 AND price_per_seat));

CREATE TABLE booking.wait_requests (
    id text PRIMARY KEY,
    studio_id text NOT NULL REFERENCES booking.inventory_studios,
    guest_id text NOT NULL,
    queue_position bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
    version integer NOT NULL DEFAULT 1,
    preferences jsonb NOT NULL
);
CREATE INDEX wait_queue ON booking.wait_requests (studio_id, queue_position);

CREATE TABLE booking.offers (
    id text PRIMARY KEY,
    request_id text NOT NULL REFERENCES booking.wait_requests,
    session_id text NOT NULL REFERENCES booking.sessions,
    version integer NOT NULL DEFAULT 1,
    service_id text NOT NULL,
    starts_at timestamptz NOT NULL,
    valid_until timestamptz NOT NULL,
    seats integer NOT NULL CHECK (seats > 0),
    total_minor bigint NOT NULL CHECK (total_minor >= 0),
    deposit_minor bigint NOT NULL CHECK (deposit_minor BETWEEN 0 AND total_minor),
    status text NOT NULL CHECK (status IN
        ('open','expired','declined','replaced','stale','held','confirmed','released')),
    booking_id text UNIQUE,
    CHECK ((status IN ('held','confirmed','released')) = (booking_id IS NOT NULL))
);
CREATE UNIQUE INDEX one_live_offer_per_request ON booking.offers(request_id)
    WHERE status IN ('open','held','confirmed');
CREATE INDEX session_offers ON booking.offers(session_id, status);
CREATE INDEX outstanding_deadlines ON booking.offers(valid_until) WHERE status='open';

CREATE TABLE booking.inventory_commands (
    studio_id text NOT NULL,
    guest_id text NOT NULL,
    command_id text NOT NULL,
    operation text NOT NULL,
    input jsonb NOT NULL,
    result jsonb NOT NULL,
    PRIMARY KEY (studio_id, guest_id, command_id)
);

-- Open offers take a turn in the queue. Only a hold or confirmation occupies seats.
CREATE VIEW booking.inventory_availability AS
SELECT s.id, s.capacity
    - COALESCE((SELECT sum(b.seats) FROM booking.original_bookings b
                WHERE b.session_id=s.id AND NOT b.canceled), 0)
    - COALESCE((SELECT sum(o.seats) FROM booking.offers o
                WHERE o.session_id=s.id AND o.status IN ('held','confirmed')), 0) AS free,
    COALESCE((SELECT sum(o.seats) FROM booking.offers o WHERE o.session_id=s.id
                AND o.status='open' AND o.valid_until > statement_timestamp()), 0) AS offered
FROM booking.sessions s;

CREATE FUNCTION booking.in_window(windows jsonb, local_start timestamp)
RETURNS boolean LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT EXISTS (
        SELECT FROM jsonb_array_elements(windows) w
        WHERE w->'weekdays' @> to_jsonb(extract(isodow FROM local_start)::int)
          AND local_start::time >= (w->>'earliest_local')::time
    )
$$;
