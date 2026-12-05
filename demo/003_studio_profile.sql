UPDATE booking.inventory_studios SET display_name='Гончарная студия', payment_profile_id='demo-clay'
WHERE id='studio-clay';
UPDATE booking.services SET display_name='Гончарный круг' WHERE studio_id='studio-clay' AND id='wheel';
