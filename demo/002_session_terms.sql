INSERT INTO booking.inventory_studios VALUES ('studio-clay','Europe/Moscow');
INSERT INTO booking.services VALUES ('studio-clay','wheel');
UPDATE booking.sessions SET service_id='wheel', price_per_seat=250000, deposit_per_seat=50000
WHERE studio_id='studio-clay' AND id='ses-fri-01';
INSERT INTO booking.sessions (id, studio_id, starts_at, capacity, service_id, price_per_seat, deposit_per_seat)
VALUES ('ses-sat-01','studio-clay','2026-12-12T14:00:00Z',2,'wheel',270000,50000);
