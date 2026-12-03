-- Rollback for 000139_meetings_mvp.
-- Drops child tables first; indexes are dropped together with their tables.
DROP TABLE IF EXISTS meeting_risks;
DROP TABLE IF EXISTS meeting_action_items;
DROP TABLE IF EXISTS meetings;
