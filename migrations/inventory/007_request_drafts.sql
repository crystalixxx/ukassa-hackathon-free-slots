CREATE TABLE booking.request_drafts (
    id text PRIMARY KEY,
    studio_id text NOT NULL,
    guest_id text NOT NULL,
    service_id text NOT NULL,
    -- A replacement can point to an unsubmitted draft or a wait request.
    -- Both use the same ID before and after submission.
    replaces text,
    created_at timestamptz NOT NULL DEFAULT now(),
    closed boolean NOT NULL DEFAULT false,
    FOREIGN KEY (studio_id, service_id) REFERENCES booking.services(studio_id, id)
);
CREATE INDEX request_drafts_guest ON booking.request_drafts(studio_id, guest_id);
