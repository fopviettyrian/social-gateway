-- Migration: Add soft delete fields to posts table
-- Date: 2025-12-10
-- Description: Adds is_deleted boolean flag and deleted_at timestamp for soft delete functionality

-- Add is_deleted column (default false)
ALTER TABLE posts ADD COLUMN IF NOT EXISTS is_deleted BOOLEAN DEFAULT false;

-- Add deleted_at timestamp column
ALTER TABLE posts ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMP;

-- Create index on is_deleted for faster queries
CREATE INDEX IF NOT EXISTS idx_posts_is_deleted ON posts(is_deleted);

-- Update existing posts to have is_deleted = false (if column was added without default)
UPDATE posts SET is_deleted = false WHERE is_deleted IS NULL;

-- Make is_deleted NOT NULL after setting defaults
ALTER TABLE posts ALTER COLUMN is_deleted SET NOT NULL;

-- Add comment to columns
COMMENT ON COLUMN posts.is_deleted IS 'Soft delete flag - true if post is deleted';
COMMENT ON COLUMN posts.deleted_at IS 'Timestamp when post was soft deleted';
