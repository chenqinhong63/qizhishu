-- Usage metering, tenant price book, and tenant-scoped bot identity.

CREATE TABLE IF NOT EXISTS model_usage_events (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    session_id VARCHAR(36) NOT NULL DEFAULT '',
    model VARCHAR(128) NOT NULL DEFAULT '',
    kind VARCHAR(32) NOT NULL DEFAULT 'chat',
    purpose VARCHAR(64) NOT NULL DEFAULT '',
    prompt_tokens INTEGER NOT NULL DEFAULT 0,
    completion_tokens INTEGER NOT NULL DEFAULT 0,
    total_tokens INTEGER NOT NULL DEFAULT 0,
    estimated BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_model_usage_events_tenant_time
    ON model_usage_events (tenant_id, created_at);

CREATE TABLE IF NOT EXISTS usage_prices (
    tenant_id BIGINT NOT NULL,
    model VARCHAR(128) NOT NULL,
    input_per_million NUMERIC(18, 6) NOT NULL DEFAULT 0,
    output_per_million NUMERIC(18, 6) NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tenant_id, model)
);

DROP INDEX IF EXISTS idx_im_channels_bot_identity;
CREATE UNIQUE INDEX IF NOT EXISTS idx_im_channels_bot_identity
    ON im_channels (tenant_id, bot_identity)
    WHERE deleted_at IS NULL AND bot_identity != '';
