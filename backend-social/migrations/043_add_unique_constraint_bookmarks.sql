-- Migration 043: Add unique constraint to bookmarks table
-- This prevents duplicate bookmark records (one user can only bookmark a post once)
-- Created: 2025-12-22
-- Purpose: Fix bookmark/unbookmark state synchronization issue

-- Step 1: Clean up any existing duplicates (keep oldest record)
DELETE FROM bookmarks a USING bookmarks b
WHERE a.id > b.id 
AND a.user_id = b.user_id 
AND a.post_id = b.post_id;

-- Step 2: Add unique constraint to prevent future duplicates
ALTER TABLE bookmarks 
ADD CONSTRAINT unique_user_post_bookmark 
UNIQUE (user_id, post_id);

-- Step 3: Create index for performance optimization
CREATE INDEX IF NOT EXISTS idx_bookmarks_user_post 
ON bookmarks(user_id, post_id);

-- Migration complete!
