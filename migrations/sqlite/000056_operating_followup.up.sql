-- Operating follow-up: knowledge-gap handling and the boss daily report.
-- SQLite counterpart of versioned 000141.

CREATE TABLE IF NOT EXISTS knowledge_gap_states (
    tenant_id BIGINT NOT NULL,
    question_key VARCHAR(512) NOT NULL,
    question TEXT NOT NULL DEFAULT '',
    status VARCHAR(16) NOT NULL DEFAULT 'open',
    contribution_id VARCHAR(36) NOT NULL DEFAULT '',
    assignee VARCHAR(128) NOT NULL DEFAULT '',
    updated_by VARCHAR(36) NOT NULL DEFAULT '',
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tenant_id, question_key)
);

CREATE TABLE IF NOT EXISTS daily_report_settings (
    tenant_id BIGINT PRIMARY KEY,
    enabled BOOLEAN NOT NULL DEFAULT 0,
    channel_id VARCHAR(36) NOT NULL DEFAULT '',
    recipient_user_id VARCHAR(128) NOT NULL DEFAULT '',
    chat_id VARCHAR(128) NOT NULL DEFAULT '',
    chat_type VARCHAR(16) NOT NULL DEFAULT 'direct',
    last_sent_date VARCHAR(10) NOT NULL DEFAULT '',
    last_error TEXT NOT NULL DEFAULT '',
    updated_by VARCHAR(36) NOT NULL DEFAULT '',
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
