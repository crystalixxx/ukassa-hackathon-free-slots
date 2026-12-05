-- A guest can try the complete waitlist flow before the demo shop is connected.
INSERT INTO booking.sessions (id, studio_id, service_id, starts_at, capacity, price_per_seat, deposit_per_seat)
VALUES ('ses-sun-no-deposit', 'studio-clay', 'wheel',
        (date_trunc('week', now() AT TIME ZONE 'Europe/Moscow') + interval '13 days 17 hours') AT TIME ZONE 'Europe/Moscow',
        2, 250000, 0);
