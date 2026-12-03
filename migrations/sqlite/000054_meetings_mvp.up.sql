-- Meeting assistant MVP (SQLite / Lite counterpart of versioned 000139).
-- Spec: docs/customization/specs/meeting-mvp-database.md
--
-- Type mapping follows the other SQLite migrations: JSONB -> TEXT,
-- TIMESTAMPTZ -> DATETIME, boolean defaults as 0/1. DATE stays DATE so the
-- go-sqlite3 driver parses it into time.Time, matching PostgreSQL behaviour.
-- No foreign keys: archived_kb_id / archived_knowledge_id are logical references.

CREATE TABLE IF NOT EXISTS meetings (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    title VARCHAR(255) NOT NULL,
    meeting_date DATE NOT NULL,
    project_name VARCHAR(128) NOT NULL DEFAULT '',
    customer_name VARCHAR(128) NOT NULL DEFAULT '',
    department_name VARCHAR(128) NOT NULL DEFAULT '',
    participants TEXT NOT NULL DEFAULT '[]',
    raw_transcript TEXT NOT NULL DEFAULT '',
    transcript_hash VARCHAR(64) NOT NULL DEFAULT '',
    transcript_length INTEGER NOT NULL DEFAULT 0,
    summary TEXT NOT NULL DEFAULT '',
    discussions TEXT NOT NULL DEFAULT '[]',
    conclusions TEXT NOT NULL DEFAULT '[]',
    status VARCHAR(32) NOT NULL DEFAULT 'draft',
    generation_version INTEGER NOT NULL DEFAULT 0,
    model_id VARCHAR(64) NOT NULL DEFAULT '',
    last_task_id VARCHAR(64) NOT NULL DEFAULT '',
    generation_started_at DATETIME,
    generated_at DATETIME,
    generation_error TEXT NOT NULL DEFAULT '',
    raw_ai_output TEXT,
    archive_status VARCHAR(32) NOT NULL DEFAULT 'not_archived',
    archived_kb_id VARCHAR(36) NOT NULL DEFAULT '',
    archived_knowledge_id VARCHAR(36) NOT NULL DEFAULT '',
    archive_error TEXT NOT NULL DEFAULT '',
    archived_at DATETIME,
    created_by VARCHAR(36) NOT NULL DEFAULT '',
    updated_by VARCHAR(36) NOT NULL DEFAULT '',
    confirmed_by VARCHAR(36) NOT NULL DEFAULT '',
    confirmed_at DATETIME,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at DATETIME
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
    is_edited BOOLEAN NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at DATETIME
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
    is_edited BOOLEAN NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at DATETIME
);

CREATE INDEX IF NOT EXISTS idx_meeting_risks_meeting_kind
    ON meeting_risks(tenant_id, meeting_id, kind, sort_order) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_meeting_risks_status
    ON meeting_risks(tenant_id, kind, status, severity) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_meeting_risks_deleted_at ON meeting_risks(deleted_at);
