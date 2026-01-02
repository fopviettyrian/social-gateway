-- Migration 042: Add unique constraint to retweets table
-- This prevents duplicate retweet records (one user can only retweet a post once)
-- Created: 2025-12-22
-- Purpose: Fix retweet/unretweet state synchronization issue

-- Step 1: Clean up any existing duplicates (keep oldest record)
DELETE FROM retweets a USING retweets b
WHERE a.id > b.id 
AND a.user_id = b.user_id 
AND a.post_id = b.post_id;

-- Step 2: Add unique constraint to prevent future duplicates
ALTER TABLE retweets 
ADD CONSTRAINT unique_user_post_retweet 
UNIQUE (user_id, post_id);

-- Step 3: Create index for performance optimization
CREATE INDEX IF NOT EXISTS idx_retweets_user_post 
ON retweets(user_id, post_id);

-- Migration complete!
