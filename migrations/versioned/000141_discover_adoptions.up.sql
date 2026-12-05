-- Records which recommended Discover items a workspace has already added.
-- resource_id is the knowledge base or skill catalog row created for that item.
-- No foreign keys: deleting the knowledge base or skill later must not block
-- the workspace from adding the recommended item again.

CREATE TABLE IF NOT EXISTS discover_adoptions (
    tenant_id BIGINT NOT NULL,
    item_id VARCHAR(64) NOT NULL,
    kind VARCHAR(16) NOT NULL,
    resource_id VARCHAR(36) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tenant_id, item_id)
);
