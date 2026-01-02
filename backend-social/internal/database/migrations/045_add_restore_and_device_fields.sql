-- Migration 045: Add account restore request tracking and device notice fields to users table
-- Date: 2025-12-26
-- Related: Account restore functionality and device notification system

-- Add account restore request tracking fields
ALTER TABLE users ADD COLUMN IF NOT EXISTS restore_last_requested_at TIMESTAMP;
ALTER TABLE users ADD COLUMN IF NOT EXISTS restore_request_count INTEGER DEFAULT 0;
ALTER TABLE users ADD COLUMN IF NOT EXISTS restore_token_expires_at TIMESTAMP;
ALTER TABLE users ADD COLUMN IF NOT EXISTS restore_token_used_at TIMESTAMP;

-- Add device notice expiration field
ALTER TABLE users ADD COLUMN IF NOT EXISTS device_notice_expires_at TIMESTAMP;

-- Add comments for documentation
COMMENT ON COLUMN users.restore_last_requested_at IS 'Timestamp of last account restore request';
COMMENT ON COLUMN users.restore_request_count IS 'Number of restore requests made (for rate limiting)';
COMMENT ON COLUMN users.restore_token_expires_at IS 'Expiration time for account restore token';
COMMENT ON COLUMN users.restore_token_used_at IS 'Timestamp when restore token was successfully used';
COMMENT ON COLUMN users.device_notice_expires_at IS 'Expiration time for device restore notice banner';
