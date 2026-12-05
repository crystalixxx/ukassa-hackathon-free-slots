CREATE TABLE agent.messages (
    seq bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    studio_id text NOT NULL,
    guest_id text NOT NULL,
    id text NOT NULL,
    body jsonb NOT NULL,
    UNIQUE (studio_id, guest_id, id)
);

CREATE TABLE agent.inbox (
    event_id text PRIMARY KEY,
    event jsonb NOT NULL
);
