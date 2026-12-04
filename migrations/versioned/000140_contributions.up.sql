-- Migration: 000140_contributions
-- Employee content contributions awaiting review, plus the per-tenant target
-- knowledge base they are filed into once approved.
--
-- Design notes:
--   * No foreign keys: target_kb_id / knowledge_id are logical references, so
--     deleting a knowledge document never removes the contribution record.
--   * tenant_id is NOT NULL on both tables for hard tenant isolation; every
--     query in the repository filters on it.
--   * status values are validated in the application layer, like other tables.
--   * All statements are idempotent (IF NOT EXISTS).

CREATE TABLE IF NOT EXISTS contributions (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    submitter_id VARCHAR(36) NOT NULL,
    submitter_name VARCHAR(128) NOT NULL DEFAULT '',
    title VARCHAR(255) NOT NULL DEFAULT '',
    content TEXT NOT NULL,
    content_hash VARCHAR(64) NOT NULL DEFAULT '',
    source_session_id VARCHAR(36) NOT NULL DEFAULT '',
    source_message_id VARCHAR(36) NOT NULL DEFAULT '',
    status VARCHAR(16) NOT NULL DEFAULT 'pending',
    reviewer_id VARCHAR(36) NOT NULL DEFAULT '',
    review_note TEXT NOT NULL DEFAULT '',
    target_kb_id VARCHAR(36) NOT NULL DEFAULT '',
    knowledge_id VARCHAR(36) NOT NULL DEFAULT '',
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_contributions_tenant_status_created
    ON contributions(tenant_id, status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_contributions_tenant_submitter_created
    ON contributions(tenant_id, submitter_id, created_at DESC);

CREATE TABLE IF NOT EXISTS contribution_settings (
    tenant_id BIGINT PRIMARY KEY,
    target_kb_id VARCHAR(36) NOT NULL DEFAULT '',
    updated_by VARCHAR(36) NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);