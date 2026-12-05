-- Two one-seat bookings for the Friday fixture. Applied once per development database.
INSERT INTO booking.sessions (id, studio_id, starts_at, capacity)
VALUES ('ses-fri-01', 'studio-clay', '2026-12-11T16:30:00Z', 2);
INSERT INTO booking.original_bookings (id, session_id, seats)
VALUES ('seed-1', 'ses-fri-01', 1), ('seed-2', 'ses-fri-01', 1);
