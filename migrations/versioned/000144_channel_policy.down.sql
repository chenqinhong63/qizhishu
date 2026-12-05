DROP TABLE IF EXISTS session_leads;
ALTER TABLE messages DROP COLUMN IF EXISTS feedback;
ALTER TABLE im_channels DROP COLUMN IF EXISTS rate_limit_per_minute;
ALTER TABLE im_channels DROP COLUMN IF EXISTS handoff_hint;
ALTER TABLE im_channels DROP COLUMN IF EXISTS handoff_enabled;
ALTER TABLE im_channels DROP COLUMN IF EXISTS fallback_reply;
ALTER TABLE im_channels DROP COLUMN IF EXISTS knowledge_base_ids;
