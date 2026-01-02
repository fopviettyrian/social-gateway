-- ============================================================================
-- Migration 042: Add is_2fa_enabled column to users table
-- ============================================================================
-- Created: 2025-12-22 07:48 (Asia/Saigon, UTC+7)
-- Author: Cline AI Assistant
-- Purpose: Fix "column is_2fa_enabled does not exist" error when disabling TOTP
-- 
-- ISSUE DESCRIPTION:
-- - User cannot disable TOTP 2FA due to missing database column
-- - Error: "column 'is_2fa_enabled' of relation 'users' does not exist (SQLSTATE 42703)"
-- - Root Cause: Code references is_2fa_enabled but column was never created in database
--
-- BACKGROUND:
-- - User model has Is2FAEnabled field (user.go line 33)
-- - DisableTOTP() tries to update is_2fa_enabled (security.go line 752)
-- - Previous session fixed code but forgot to create migration
-- - Migration 008 mentioned in reports does not exist in this repo
--
-- SOLUTION:
-- - Add missing column with default value FALSE
-- - Create index for query performance
-- - Sync existing TOTP users (set is_2fa_enabled = totp_enabled)
-- - Add documentation comment
--
-- SYNC STRATEGY (Option 3):
-- - Keep both totp_enabled and is_2fa_enabled in sync
-- - totp_enabled = source of truth (new system)
-- - is_2fa_enabled = legacy field (backward compatibility)
-- - Both fields updated together in EnableTOTP() and DisableTOTP()
-- ============================================================================

-- Step 1: Add the missing column
-- Using IF NOT EXISTS for safety (idempotent migration)
ALTER TABLE users 
ADD COLUMN IF NOT EXISTS is_2fa_enabled BOOLEAN DEFAULT FALSE;

-- Step 2: Create index for performance
-- Queries filtering by 2FA status will be faster
CREATE INDEX IF NOT EXISTS idx_users_is_2fa_enabled 
ON users(is_2fa_enabled) 
WHERE is_2fa_enabled = TRUE;

-- Step 3: Sync existing TOTP users
-- Users who already enabled TOTP should have both fields = TRUE
-- This ensures consistency for existing data
UPDATE users 
SET is_2fa_enabled = totp_enabled 
WHERE totp_enabled = TRUE;

-- Step 4: Add documentation comment
COMMENT ON COLUMN users.is_2fa_enabled IS 
'Legacy 2FA flag synced with totp_enabled. Option 3 sync strategy: both fields updated together for backward compatibility. See security.go EnableTOTP() and DisableTOTP().';

-- ============================================================================
-- VERIFICATION QUERIES (Run after migration to verify)
-- ============================================================================

-- 1. Check column exists
-- \d users

-- 2. Check index created
-- \di idx_users_is_2fa_enabled

-- 3. Verify sync worked
-- SELECT username, email, totp_enabled, is_2fa_enabled 
-- FROM users 
-- WHERE totp_enabled = TRUE OR is_2fa_enabled = TRUE;

-- 4. Count synced users
-- SELECT 
--   COUNT(*) FILTER (WHERE totp_enabled = TRUE) as totp_users,
--   COUNT(*) FILTER (WHERE is_2fa_enabled = TRUE) as 2fa_users,
--   COUNT(*) FILTER (WHERE totp_enabled = TRUE AND is_2fa_enabled = TRUE) as synced_users
-- FROM users;

-- Expected result: totp_users = 2fa_users = synced_users

-- ============================================================================
-- ROLLBACK (If needed)
-- ============================================================================

-- DROP INDEX IF EXISTS idx_users_is_2fa_enabled;
-- ALTER TABLE users DROP COLUMN IF EXISTS is_2fa_enabled;

-- ============================================================================
-- SUCCESS CRITERIA
-- ============================================================================
-- ✅ Column is_2fa_enabled exists in users table
-- ✅ DisableTOTP() works without error
-- ✅ EnableTOTP() works without error  
-- ✅ Existing TOTP users have both fields = TRUE
-- ✅ New TOTP enable/disable syncs both fields
-- ✅ Frontend security settings displays correctly
-- ============================================================================
