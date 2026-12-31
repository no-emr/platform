-- Events written with the data they describe, webhook delivery of events, and
-- enforced request limits.

-- Events of fact writes, inserted in the same transaction as the facts. The
-- dispatcher publishes them on the events topic and deletes them. IDs and
-- counts only: no clinical content.
CREATE TABLE event_outbox (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    event_key TEXT NOT NULL,
    payload BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_event_outbox_tenant ON event_outbox(tenant_id);

ALTER TABLE event_outbox ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_policy ON event_outbox
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);
GRANT INSERT ON event_outbox TO noemr_app;

-- HTTPS endpoints that receive an organization's events
CREATE TABLE webhook (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    url TEXT NOT NULL CHECK (length(url) <= 2000),
    label TEXT NOT NULL DEFAULT '',
    event_types TEXT[] NOT NULL DEFAULT '{}',   -- empty: every event type
    secret_enc BYTEA NOT NULL,                  -- signing secret under the tenant's data key
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, id)
);

ALTER TABLE webhook ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_policy ON webhook
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);
GRANT SELECT, INSERT, DELETE ON webhook TO noemr_app;

-- One event to send to one webhook. The payload is kept (encrypted) only while pending.
CREATE TABLE webhook_delivery (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    webhook_id UUID NOT NULL,
    event_id TEXT NOT NULL,
    event_type TEXT NOT NULL,
    payload_enc BYTEA,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'delivered', 'failed')),
    attempts INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    lease_until TIMESTAMPTZ,                    -- set while a dispatcher is sending it
    last_error TEXT,                            -- error class (http_500, timeout, ...), never a response body
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at TIMESTAMPTZ,
    UNIQUE (webhook_id, event_id),
    FOREIGN KEY (tenant_id, webhook_id) REFERENCES webhook(tenant_id, id) ON DELETE CASCADE,
    CHECK (status <> 'pending' OR payload_enc IS NOT NULL)
);
CREATE INDEX idx_webhook_delivery_due ON webhook_delivery(next_attempt_at) WHERE status = 'pending';
CREATE INDEX idx_webhook_delivery_done ON webhook_delivery(completed_at) WHERE status <> 'pending';
CREATE INDEX idx_webhook_delivery_tenant ON webhook_delivery(tenant_id, webhook_id);

ALTER TABLE webhook_delivery ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_policy ON webhook_delivery
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);
GRANT SELECT, INSERT ON webhook_delivery TO noemr_app;

-- Requests counted in the current hour and day (UTC), shared by every service.
-- Written by the schema owner only, like api_key.
CREATE TABLE tenant_usage (
    tenant_id UUID PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE,
    hour_start TIMESTAMPTZ NOT NULL,
    hour_count INTEGER NOT NULL,
    day_start TIMESTAMPTZ NOT NULL,
    day_count INTEGER NOT NULL
);
ALTER TABLE tenant_usage ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_policy ON tenant_usage
    USING (tenant_id = current_setting('app.tenant_id', true)::UUID)
    WITH CHECK (tenant_id = current_setting('app.tenant_id', true)::UUID);

-- The limits were stored but never enforced, with a default (100/hour) too low
-- to enforce. Rows still on that default move to the new one; 0 is unlimited.
ALTER TABLE tenants ALTER COLUMN rate_limit_per_hour SET DEFAULT 3600;
ALTER TABLE tenants ALTER COLUMN rate_limit_per_day SET DEFAULT 50000;
UPDATE tenants SET rate_limit_per_hour = 3600, rate_limit_per_day = 50000
WHERE rate_limit_per_hour = 100 AND rate_limit_per_day = 1000;
