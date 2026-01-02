-- Migration 041: Add unique constraint to likes table
-- This prevents duplicate like records (one user can only like a post once)
-- Created: 2025-12-22
-- Purpose: Fix like/unlike state synchronization issue

-- Step 1: Clean up any existing duplicates (keep oldest record)
-- This finds duplicates and deletes all but the first one
DELETE FROM likes a USING likes b
WHERE a.id > b.id 
AND a.user_id = b.user_id 
AND a.post_id = b.post_id;

-- Step 2: Add unique constraint to prevent future duplicates
-- This ensures that (user_id, post_id) combination is unique
ALTER TABLE likes 
ADD CONSTRAINT unique_user_post_like 
UNIQUE (user_id, post_id);

-- Step 3: Create index for performance optimization
-- This speeds up queries that check if a user liked a post
CREATE INDEX IF NOT EXISTS idx_likes_user_post 
ON likes(user_id, post_id);

-- Step 4: Verify likes_count accuracy after cleanup
-- This query shows posts where stored count doesn't match actual count
-- (Run manually to check, don't execute automatically)
-- SELECT 
--     p.id as post_id,
--     p.likes_count as stored_count,
--     COUNT(l.id) as actual_count,
--     (p.likes_count - COUNT(l.id)) as difference
-- FROM posts p
-- LEFT JOIN likes l ON l.post_id = p.id
-- GROUP BY p.id
-- HAVING p.likes_count != COUNT(l.id)
-- ORDER BY ABS(p.likes_count - COUNT(l.id)) DESC
-- LIMIT 50;

-- Step 5: (Optional) Fix likes_count for posts with inaccurate counts
-- Uncomment and run this if Step 4 shows discrepancies:
-- UPDATE posts p
-- SET likes_count = (
--     SELECT COUNT(*) 
--     FROM likes l 
--     WHERE l.post_id = p.id
-- )
-- WHERE p.likes_count != (
--     SELECT COUNT(*) 
--     FROM likes l 
--     WHERE l.post_id = p.id
-- );

-- Migration complete!
-- This migration ensures data integrity and prevents the "unlike but still shows liked" bug.
