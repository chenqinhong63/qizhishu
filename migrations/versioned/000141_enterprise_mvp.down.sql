-- Rollback for 000141_enterprise_mvp.
-- Drops tables in reverse dependency order; indexes are dropped together
-- with their tables.
DROP TABLE IF EXISTS onboarding_tasks;
DROP TABLE IF EXISTS contracts;
DROP TABLE IF EXISTS follow_ups;
DROP TABLE IF EXISTS customers;
