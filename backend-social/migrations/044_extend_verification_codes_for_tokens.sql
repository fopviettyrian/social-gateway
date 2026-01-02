-- Migration 044: Extend verification_codes.code column for long tokens
-- Date: 2025-12-23
-- Purpose: Support password reset tokens (32+ bytes base64url = ~44 chars)
--          instead of 6-digit codes (10 chars)

-- Extend code column from VARCHAR(10) to VARCHAR(255)
ALTER TABLE verification_codes ALTER COLUMN code TYPE VARCHAR(255);

-- Add index for faster token lookup (hashed tokens are 64 chars hex)
-- Note: Removed WHERE clause with NOW() due to immutability requirement
CREATE INDEX IF NOT EXISTS idx_verification_codes_code_type 
ON verification_codes(code, type);

-- Add comment for documentation
COMMENT ON COLUMN verification_codes.code IS 'Stores verification codes (6-10 digits) or hashed tokens (64 chars hex for sha256)';
