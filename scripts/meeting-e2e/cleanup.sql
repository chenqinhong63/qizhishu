-- Removes everything created by scripts/meeting-e2e/run.ps1 (users t10-e2e-*@example.test,
-- their personal tenants, knowledge bases, documents, chunks, embeddings and meetings).
--
--   Get-Content scripts\meeting-e2e\cleanup.sql -Raw | docker exec -i WeKnora-postgres sh -c `
--     'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -At -v ON_ERROR_STOP=1'
--
-- Scoped strictly by the e-mail pattern; runs in one transaction (ON_ERROR_STOP rolls it back).
BEGIN;
SET LOCAL session_replication_role = replica;
CREATE TEMP TABLE _u AS SELECT id AS uid, tenant_id AS tid FROM users WHERE email LIKE 't10-e2e-%@example.test';
SELECT 'target users: ' || count(*) FROM _u;
-- members that joined another tenant keep their own personal tenant row in _u via users.tenant_id
CREATE TEMP TABLE _t AS SELECT DISTINCT tid FROM _u;
CREATE TEMP TABLE _kb AS SELECT id FROM knowledge_bases WHERE tenant_id IN (SELECT tid FROM _t);
CREATE TEMP TABLE _k AS SELECT id FROM knowledges WHERE tenant_id IN (SELECT tid FROM _t);
DELETE FROM embeddings WHERE knowledge_base_id IN (SELECT id::text FROM _kb) OR knowledge_id IN (SELECT id::text FROM _k);
DELETE FROM kb_shares WHERE knowledge_base_id IN (SELECT id FROM _kb);
DELETE FROM knowledge_processing_spans WHERE knowledge_id IN (SELECT id FROM _k);
DELETE FROM knowledge_tag_relations WHERE knowledge_id IN (SELECT id FROM _k);
DELETE FROM messages WHERE knowledge_id IN (SELECT id FROM _k);
DO $$
DECLARE r record;
BEGIN
  FOR r IN
    SELECT c.table_name FROM information_schema.columns c
    JOIN information_schema.tables t ON t.table_schema = c.table_schema AND t.table_name = c.table_name
    WHERE c.table_schema = 'public' AND c.column_name = 'tenant_id' AND t.table_type = 'BASE TABLE'
      AND c.table_name NOT IN ('users', 'tenants')
  LOOP
    EXECUTE format('DELETE FROM %I WHERE tenant_id::text IN (SELECT tid::text FROM _t)', r.table_name);
  END LOOP;
END $$;
DELETE FROM auth_tokens WHERE user_id IN (SELECT uid FROM _u);
DELETE FROM users WHERE id IN (SELECT uid FROM _u);
DELETE FROM tenants WHERE id IN (SELECT tid FROM _t);
SELECT 'left users: ' || count(*) FROM users WHERE email LIKE 't10-e2e-%@example.test';
SELECT 'left meetings: ' || count(*) FROM meetings;
COMMIT;
