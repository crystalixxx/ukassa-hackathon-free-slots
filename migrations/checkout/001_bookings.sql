CREATE TABLE booking.orders (
    id text PRIMARY KEY,
    studio_id text NOT NULL,
    guest_id text NOT NULL,
    offer_id text NOT NULL UNIQUE,
    status text NOT NULL CHECK (status IN ('AWAITING_PAYMENT','CONFIRMED','CANCELED')),
    seats integer NOT NULL CHECK (seats > 0),
    total_minor bigint NOT NULL CHECK (total_minor >= 0),
    received_deposit_minor bigint NOT NULL DEFAULT 0 CHECK (received_deposit_minor >= 0)
);
