CREATE TABLE booking.sessions (
    id text PRIMARY KEY,
    studio_id text NOT NULL,
    starts_at timestamptz NOT NULL,
    capacity integer NOT NULL CHECK (capacity > 0)
);

CREATE TABLE booking.original_bookings (
    id text PRIMARY KEY,
    session_id text NOT NULL REFERENCES booking.sessions,
    seats integer NOT NULL CHECK (seats > 0),
    canceled boolean NOT NULL DEFAULT false
);

CREATE TABLE booking.cancel_commands (
    studio_id text NOT NULL,
    command_id text NOT NULL,
    booking_id text NOT NULL REFERENCES booking.original_bookings,
    PRIMARY KEY (studio_id, command_id)
);

CREATE TABLE booking.outbox (
    seq bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    event_id text NOT NULL UNIQUE,
    event jsonb NOT NULL,
    delivered_at timestamptz
);
