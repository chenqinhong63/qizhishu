-- Migration: 000141_enterprise_mvp
-- Enterprise management MVP (Route A, generic pilot): sales follow-up,
-- contract ledger and employee onboarding checklist. Notifications reuse
-- the existing notifications table (000128); audit reuses audit_logs
-- (000044); no notices table and no audit_logs table are created here.
--
-- Design notes:
--   * No foreign keys / cascades: customer_id and file_id are logical
--     references only, so deleting a customer or a knowledge document
--     never removes follow-up, contract or onboarding records.
--   * Every table carries tenant_id BIGINT NOT NULL for hard multi-tenant
--     isolation; every query in the repository filters on it.
--   * Enum values (stage, value_level, status) are validated in the
--     application layer, consistent with other WeKnora tables; no PG
--     enum types are created. Initial values: stage 'lead',
--     value_level 'medium', contracts status 'active'.
--   * Amounts are NUMERIC(18,2), nullable; the application never invents
--     amounts, it only reads them from these tables.
--   * All statements are idempotent (IF NOT EXISTS).

CREATE TABLE IF NOT EXISTS customers (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    name VARCHAR(255) NOT NULL,
    contact_name VARCHAR(128) NOT NULL DEFAULT '',
    contact_way VARCHAR(128) NOT NULL DEFAULT '',
    owner_id VARCHAR(36) NOT NULL DEFAULT '',
    stage VARCHAR(32) NOT NULL DEFAULT 'lead',
    value_level VARCHAR(16) NOT NULL DEFAULT 'medium',
    amount NUMERIC(18,2),
    last_followed_at TIMESTAMPTZ,
    next_follow_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_customers_tenant_owner_created
    ON customers(tenant_id, owner_id, created_at DESC) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_customers_tenant_stage
    ON customers(tenant_id, stage) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_customers_tenant_next_follow
    ON customers(tenant_id, next_follow_at) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_customers_deleted_at ON customers(deleted_at);

CREATE TABLE IF NOT EXISTS follow_ups (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    customer_id VARCHAR(36) NOT NULL,
    author_id VARCHAR(36) NOT NULL DEFAULT '',
    result TEXT NOT NULL,
    next_follow_at TIMESTAMPTZ,
    note TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_follow_ups_tenant_customer_created
    ON follow_ups(tenant_id, customer_id, created_at DESC) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_follow_ups_tenant_author_created
    ON follow_ups(tenant_id, author_id, created_at DESC) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_follow_ups_deleted_at ON follow_ups(deleted_at);

CREATE TABLE IF NOT EXISTS contracts (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    name VARCHAR(255) NOT NULL,
    counterparty VARCHAR(255) NOT NULL,
    customer_id VARCHAR(36),
    amount NUMERIC(18,2),
    start_date DATE,
    end_date DATE NOT NULL,
    owner_id VARCHAR(36) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'active',
    file_id VARCHAR(36),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_contracts_tenant_end_date
    ON contracts(tenant_id, end_date) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_contracts_tenant_status_end_date
    ON contracts(tenant_id, status, end_date) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_contracts_tenant_owner
    ON contracts(tenant_id, owner_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_contracts_deleted_at ON contracts(deleted_at);

CREATE TABLE IF NOT EXISTS onboarding_tasks (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    employee_name VARCHAR(128) NOT NULL,
    join_date DATE,
    item VARCHAR(255) NOT NULL,
    owner_id VARCHAR(36) NOT NULL DEFAULT '',
    done BOOLEAN NOT NULL DEFAULT FALSE,
    done_at TIMESTAMPTZ,
    due_date DATE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_onboarding_tenant_join_date
    ON onboarding_tasks(tenant_id, join_date) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_onboarding_tenant_done_due
    ON onboarding_tasks(tenant_id, done, due_date) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_onboarding_tenant_owner
    ON onboarding_tasks(tenant_id, owner_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_onboarding_deleted_at ON onboarding_tasks(deleted_at);
