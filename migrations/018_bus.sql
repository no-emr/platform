-- The PostgreSQL message bus (pkg/bus/postgres), the default transport.
-- Not tenant tables: the services' own connection reads them, and the
-- application role (noemr_app) has no access. Delivered messages are deleted.

-- A consumer of a topic. A message published to a topic is copied to every
-- subscription that exists then, as each Kafka consumer group reads all of it.
CREATE TABLE bus_subscription (
    topic TEXT NOT NULL,
    consumer TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (topic, consumer)
);

CREATE TABLE bus_message (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    topic TEXT NOT NULL,
    consumer TEXT NOT NULL,
    -- Messages with the same key are delivered in order; '' orders nothing
    msg_key BYTEA NOT NULL DEFAULT ''::bytea,
    value BYTEA NOT NULL,
    attributes JSONB NOT NULL DEFAULT '{}'::jsonb,
    -- Deliveries so far
    attempts INTEGER NOT NULL DEFAULT 0,
    -- Not delivered before this (backoff after a failure)
    available_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- Being handled until this; a crashed worker's lease runs out
    leased_until TIMESTAMPTZ,
    published_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (topic, consumer) REFERENCES bus_subscription(topic, consumer) ON DELETE CASCADE
);

CREATE INDEX idx_bus_message_ready ON bus_message(topic, consumer, id);
CREATE INDEX idx_bus_message_key ON bus_message(topic, consumer, msg_key, id);

REVOKE ALL ON bus_subscription, bus_message FROM PUBLIC;

-- The platform's routes (pkg/bus.Topology), so nothing published before a
-- service first starts is lost
INSERT INTO bus_subscription (topic, consumer) VALUES
    ('processing', 'processor'),
    ('events', 'dispatcher'),
    ('dead-letter-queue', 'ops')
ON CONFLICT DO NOTHING;
