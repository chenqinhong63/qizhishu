-- Tenant-level Tencent Docs authorization for message-channel bots.
-- One row per workspace. credentials holds the encrypted token JSON.

CREATE TABLE IF NOT EXISTS tencent_docs_channel_auth (
    tenant_id BIGINT PRIMARY KEY,
    credentials TEXT NOT NULL,
    display_name VARCHAR(128) NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
