-- Local development credentials. The application processes do not use the bootstrap role.
CREATE ROLE booking_dev LOGIN PASSWORD 'booking_dev';
CREATE ROLE agent_dev LOGIN PASSWORD 'agent_dev';
CREATE SCHEMA booking AUTHORIZATION booking_dev;
CREATE SCHEMA agent AUTHORIZATION agent_dev;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
