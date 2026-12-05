-- Existing orders predate the consent snapshot.
ALTER TABLE booking.orders ADD COLUMN accepted_quote jsonb;
CREATE TABLE booking.accept_commands (
    studio_id text NOT NULL,
    guest_id text NOT NULL,
    command_id text NOT NULL,
    booking_id text NOT NULL REFERENCES booking.orders(id),
    accepted_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (studio_id, guest_id, command_id)
);
