ALTER TABLE booking.outbox
    ADD COLUMN next_attempt_at timestamptz NOT NULL DEFAULT '-infinity',
    ADD COLUMN delivery_attempts bigint NOT NULL DEFAULT 0;

CREATE INDEX outbox_recipient_pending ON booking.outbox
    ((event->>'studio_id'), (event->>'guest_id'), seq)
    WHERE delivered_at IS NULL;
