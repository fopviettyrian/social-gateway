-- Migration 045: Add email_notifications_enabled column to users table
-- This column is required for the notification preferences feature
-- Default value is true to enable email notifications by default

ALTER TABLE users 
ADD COLUMN IF NOT EXISTS email_notifications_enabled BOOLEAN NOT NULL DEFAULT true;

-- Create index for faster queries (optional but recommended)
CREATE INDEX IF NOT EXISTS idx_users_email_notifications_enabled 
ON users(email_notifications_enabled);

-- Add comment to document the column
COMMENT ON COLUMN users.email_notifications_enabled IS 'Controls whether the user wants to receive email notifications';
