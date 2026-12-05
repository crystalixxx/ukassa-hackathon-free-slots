CREATE SCHEMA IF NOT EXISTS booking;

CREATE TABLE booking.checkout_orders (
    id text PRIMARY KEY,
    studio_id text NOT NULL,
    guest_id text NOT NULL,
    offer_id text NOT NULL,
    store_id text NOT NULL,
    quote jsonb NOT NULL,
    starts_at timestamptz NOT NULL,
    hold_until timestamptz NOT NULL,
    status text NOT NULL CHECK (status IN ('AWAITING_PAYMENT', 'CONFIRMED', 'CANCELED')),
    reason text NOT NULL DEFAULT '',
    version integer NOT NULL DEFAULT 1,
    confirmed_at timestamptz,
    UNIQUE (studio_id, offer_id),
    UNIQUE (id, studio_id, guest_id),
    UNIQUE (id, store_id),
    CHECK ((status = 'CONFIRMED') = (confirmed_at IS NOT NULL))
);

CREATE TABLE booking.checkout_consents (
    booking_id text PRIMARY KEY REFERENCES booking.checkout_orders,
    offer_version integer NOT NULL CHECK (offer_version > 0),
    deposit_minor bigint NOT NULL CHECK (deposit_minor > 0),
    currency text NOT NULL,
    consented_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE booking.checkout_commands (
    studio_id text NOT NULL,
    guest_id text NOT NULL,
    command_id text NOT NULL,
    offer_id text NOT NULL,
    offer_version integer NOT NULL,
    booking_id text NOT NULL,
    PRIMARY KEY (studio_id, guest_id, command_id),
    FOREIGN KEY (booking_id, studio_id, guest_id)
        REFERENCES booking.checkout_orders (id, studio_id, guest_id)
);

CREATE TABLE booking.checkout_invoices (
    booking_id text PRIMARY KEY,
    store_id text NOT NULL,
    status text CHECK (status IN ('ISSUING', 'PENDING', 'PAID', 'CANCELED', 'REVIEW')),
    issue_started_at timestamptz,
    invoice_id text,
    payment_id text,
    payment_url text NOT NULL DEFAULT '',
    due_at timestamptz,
    FOREIGN KEY (booking_id, store_id) REFERENCES booking.checkout_orders (id, store_id),
    UNIQUE (store_id, invoice_id),
    UNIQUE (store_id, payment_id),
    CHECK (status IS DISTINCT FROM 'PAID' OR payment_id IS NOT NULL)
);

CREATE INDEX checkout_invoices_due ON booking.checkout_invoices (due_at) WHERE due_at IS NOT NULL;
CREATE INDEX checkout_confirmed_schedule ON booking.checkout_orders (studio_id, starts_at)
    WHERE status = 'CONFIRMED';
