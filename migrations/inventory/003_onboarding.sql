ALTER TABLE booking.inventory_studios
    ADD COLUMN display_name text,
    ADD COLUMN payment_profile_id text,
    ADD COLUMN onboarding_catalog jsonb;
ALTER TABLE booking.services ADD COLUMN display_name text;

CREATE TABLE booking.access_sessions (
    token_hash bytea PRIMARY KEY CHECK (octet_length(token_hash) = 32),
    studio_id text NOT NULL REFERENCES booking.inventory_studios(id),
    role text NOT NULL CHECK (role IN ('studio','guest')),
    guest_id text,
    CHECK ((role='guest') = (guest_id IS NOT NULL))
);
