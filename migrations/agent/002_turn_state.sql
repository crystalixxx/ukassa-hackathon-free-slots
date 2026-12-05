CREATE TABLE agent.turn_state (
    studio_id text NOT NULL,
    guest_id text NOT NULL,
    body jsonb NOT NULL,
    PRIMARY KEY (studio_id, guest_id)
);
