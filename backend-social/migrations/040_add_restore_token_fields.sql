-- Migration 040: Add restore token fields for email-based account restore
-- Date: 2025-12-19
-- Security: Token hash only (never plaintext), one-time use, 15-min expiry

-- Add restore token fields to users table
ALTER TABLE users ADD COLUMN IF NOT EXISTS restore_token_hash VARCHAR(255);
ALTER TABLE users ADD COLUMN IF NOT EXISTS restore_token_expires_at TIMESTAMP;
ALTER TABLE users ADD COLUMN IF NOT EXISTS restore_token_used_at TIMESTAMP;
ALTER TABLE users ADD COLUMN IF NOT EXISTS restore_request_count INTEGER DEFAULT 0;
ALTER TABLE users ADD COLUMN IF NOT EXISTS restore_last_requested_at TIMESTAMP;

-- Indexes for performance
CREATE INDEX IF NOT EXISTS idx_users_restore_token_hash ON users(restore_token_hash) WHERE restore_token_hash IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_users_restore_token_expires_at ON users(restore_token_expires_at) WHERE restore_token_expires_at IS NOT NULL;

-- Comment for documentation
COMMENT ON COLUMN users.restore_token_hash IS 'SHA-256 hash of restore token (never plaintext)';
COMMENT ON COLUMN users.restore_token_expires_at IS '15-minute expiry for restore token';
COMMENT ON COLUMN users.restore_token_used_at IS 'Timestamp when token was used (one-time use)';
COMMENT ON COLUMN users.restore_request_count IS 'Rate limit counter for restore requests';
COMMENT ON COLUMN users.restore_last_requested_at IS 'Last time user requested restore';
