-- A new conversation can start before the guest names a catalogue activity.
ALTER TABLE booking.request_drafts ALTER COLUMN service_id DROP NOT NULL;
