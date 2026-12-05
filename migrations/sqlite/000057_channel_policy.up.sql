-- Channel policy, satisfaction, and lead capture.
-- SQLite counterpart of versioned 000144.

ALTER TABLE im_channels ADD COLUMN knowledge_base_ids TEXT NOT NULL DEFAULT '[]';
ALTER TABLE im_channels ADD COLUMN fallback_reply TEXT NOT NULL DEFAULT '';
ALTER TABLE im_channels ADD COLUMN handoff_enabled BOOLEAN NOT NULL DEFAULT 0;
ALTER TABLE im_channels ADD COLUMN handoff_hint TEXT NOT NULL DEFAULT '';
ALTER TABLE im_channels ADD COLUMN rate_limit_per_minute INTEGER NOT NULL DEFAULT 0;

ALTER TABLE messages ADD COLUMN feedback VARCHAR(8) NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS session_leads (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    session_id VARCHAR(36) NOT NULL,
    channel_id VARCHAR(36) NOT NULL DEFAULT '',
    name VARCHAR(64) NOT NULL DEFAULT '',
    phone VARCHAR(32) NOT NULL DEFAULT '',
    company VARCHAR(128) NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (session_id)
);
CREATE INDEX IF NOT EXISTS idx_session_leads_tenant ON session_leads (tenant_id);
