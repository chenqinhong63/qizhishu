DROP INDEX IF EXISTS idx_im_channels_bot_identity;
CREATE UNIQUE INDEX IF NOT EXISTS idx_im_channels_bot_identity
    ON im_channels (bot_identity)
    WHERE deleted_at IS NULL AND bot_identity != '';

DROP TABLE IF EXISTS usage_prices;
DROP TABLE IF EXISTS model_usage_events;
