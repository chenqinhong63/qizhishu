-- Migration: 000139_meetings_mvp
-- Meeting assistant MVP: minimal business tables for transcript -> minutes,
-- action items and risks/disputes/open questions.
-- Spec: docs/customization/specs/meeting-mvp-database.md
--
-- Design notes:
--   * No foreign keys / cascades: archived_kb_id and archived_knowledge_id are
--     logical references only, so deleting a knowledge document never removes
--     meeting records (and vice versa).
--   * Every table carries tenant_id NOT NULL for hard multi-tenant isolation.
--   * Enum values (status, kind, severity, ...) are validated in the application
--     layer, consistent with other WeKnora tables.
--   * All statements are idempotent (IF NOT EXISTS).

CREATE TABLE IF NOT EXISTS meetings (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    title VARCHAR(255) NOT NULL,
    meeting_date DATE NOT NULL,
    project_name VARCHAR(128) NOT NULL DEFAULT '',
    customer_name VARCHAR(128) NOT NULL DEFAULT '',
    department_name VARCHAR(128) NOT NULL DEFAULT '',
    participants JSONB NOT NULL DEFAULT '[]'::jsonb,
    raw_transcript TEXT NOT NULL DEFAULT '',
    transcript_hash VARCHAR(64) NOT NULL DEFAULT '',
    transcript_length INTEGER NOT NULL DEFAULT 0,
    summary TEXT NOT NULL DEFAULT '',
    discussions JSONB NOT NULL DEFAULT '[]'::jsonb,
    conclusions JSONB NOT NULL DEFAULT '[]'::jsonb,
    status VARCHAR(32) NOT NULL DEFAULT 'draft',
    generation_version INTEGER NOT NULL DEFAULT 0,
    model_id VARCHAR(64) NOT NULL DEFAULT '',
    last_task_id VARCHAR(64) NOT NULL DEFAULT '',
    generation_started_at TIMESTAMPTZ,
    generated_at TIMESTAMPTZ,
    generation_error TEXT NOT NULL DEFAULT '',
    raw_ai_output JSONB,
    archive_status VARCHAR(32) NOT NULL DEFAULT 'not_archived',
    archived_kb_id VARCHAR(36) NOT NULL DEFAULT '',
    archived_knowledge_id VARCHAR(36) NOT NULL DEFAULT '',
    archive_error TEXT NOT NULL DEFAULT '',
    archived_at TIMESTAMPTZ,
    created_by VARCHAR(36) NOT NULL DEFAULT '',
    updated_by VARCHAR(36) NOT NULL DEFAULT '',
    confirmed_by VARCHAR(36) NOT NULL DEFAULT '',
    confirmed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_meetings_tenant_created
    ON meetings(tenant_id, created_at DESC) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_meetings_tenant_status
    ON meetings(tenant_id, status) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_meetings_tenant_date
    ON meetings(tenant_id, meeting_date DESC) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_meetings_tenant_dims
    ON meetings(tenant_id, project_name, customer_name, department_name) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_meetings_archived_knowledge
    ON meetings(tenant_id, archived_knowledge_id) WHERE archived_knowledge_id <> '' AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_meetings_deleted_at ON meetings(deleted_at);

CREATE TABLE IF NOT EXISTS meeting_action_items (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    meeting_id VARCHAR(36) NOT NULL,
    sort_order INTEGER NOT NULL DEFAULT 0,
    title TEXT NOT NULL,
    detail TEXT NOT NULL DEFAULT '',
    assignee_user_id VARCHAR(36) NOT NULL DEFAULT '',
    assignee_name VARCHAR(128) NOT NULL DEFAULT '',
    assignee_status VARCHAR(32) NOT NULL DEFAULT 'unassigned',
    due_date DATE,
    due_date_raw VARCHAR(128) NOT NULL DEFAULT '',
    due_date_status VARCHAR(32) NOT NULL DEFAULT 'unspecified',
    priority VARCHAR(16) NOT NULL DEFAULT 'medium',
    status VARCHAR(32) NOT NULL DEFAULT 'open',
    evidence_quote TEXT NOT NULL DEFAULT '',
    evidence_line_start INTEGER NOT NULL DEFAULT 0,
    evidence_line_end INTEGER NOT NULL DEFAULT 0,
    source VARCHAR(16) NOT NULL DEFAULT 'ai',
    is_edited BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_meeting_actions_meeting
    ON meeting_action_items(tenant_id, meeting_id, sort_order) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_meeting_actions_status
    ON meeting_action_items(tenant_id, status, due_date) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_meeting_actions_assignee
    ON meeting_action_items(tenant_id, assignee_status, assignee_name) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_meeting_actions_deleted_at ON meeting_action_items(deleted_at);

CREATE TABLE IF NOT EXISTS meeting_risks (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    meeting_id VARCHAR(36) NOT NULL,
    sort_order INTEGER NOT NULL DEFAULT 0,
    kind VARCHAR(32) NOT NULL DEFAULT 'risk',
    title VARCHAR(255) NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    severity VARCHAR(16) NOT NULL DEFAULT 'medium',
    impact TEXT NOT NULL DEFAULT '',
    mitigation TEXT NOT NULL DEFAULT '',
    owner_name VARCHAR(128) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'open',
    evidence_quote TEXT NOT NULL DEFAULT '',
    evidence_line_start INTEGER NOT NULL DEFAULT 0,
    evidence_line_end INTEGER NOT NULL DEFAULT 0,
    source VARCHAR(16) NOT NULL DEFAULT 'ai',
    is_edited BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_meeting_risks_meeting_kind
    ON meeting_risks(tenant_id, meeting_id, kind, sort_order) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_meeting_risks_status
    ON meeting_risks(tenant_id, kind, status, severity) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_meeting_risks_deleted_at ON meeting_risks(deleted_at);
