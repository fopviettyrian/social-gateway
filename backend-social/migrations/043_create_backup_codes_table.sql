-- Migration 043: Create backup_codes table for TOTP backup recovery codes
-- Each backup code can only be used once for account recovery

-- Enable uuid extension if not exists
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

CREATE TABLE IF NOT EXISTS backup_codes (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    code_hash VARCHAR(255) NOT NULL, -- bcrypt hash of backup code
    is_used BOOLEAN NOT NULL DEFAULT FALSE,
    used_at TIMESTAMP NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    
    -- Constraints
    CONSTRAINT fk_backup_codes_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

-- Indexes for performance
CREATE INDEX IF NOT EXISTS idx_backup_codes_user_id ON backup_codes(user_id);
CREATE INDEX IF NOT EXISTS idx_backup_codes_user_unused ON backup_codes(user_id, is_used) WHERE is_used = FALSE;

-- Comments for documentation
COMMENT ON TABLE backup_codes IS 'Stores hashed backup codes for TOTP 2FA recovery';
COMMENT ON COLUMN backup_codes.code_hash IS 'bcrypt hash of the backup code (never store plaintext)';
COMMENT ON COLUMN backup_codes.is_used IS 'Whether this backup code has been used (one-time use only)';
COMMENT ON COLUMN backup_codes.used_at IS 'Timestamp when the backup code was used';
