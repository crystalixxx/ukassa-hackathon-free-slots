ALTER TABLE agent.turn_state ADD COLUMN thread_id text NOT NULL DEFAULT '';
ALTER TABLE agent.turn_state DROP CONSTRAINT turn_state_pkey;
ALTER TABLE agent.turn_state ADD PRIMARY KEY (studio_id, guest_id, thread_id);
CREATE INDEX message_thread ON agent.messages (studio_id, guest_id, (body->>'request_id'), seq);
