CREATE OR REPLACE FUNCTION booking.in_window(windows jsonb, local_start timestamp)
RETURNS boolean LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT EXISTS (
        SELECT FROM jsonb_array_elements(windows) w
        WHERE w->'weekdays' @> to_jsonb(extract(isodow FROM local_start)::int)
          AND (NULLIF(w->>'local_date', '') IS NULL
               OR w->>'local_date' = to_char(local_start, 'YYYY-MM-DD'))
          AND local_start::time >= (w->>'earliest_local')::time
    )
$$;
