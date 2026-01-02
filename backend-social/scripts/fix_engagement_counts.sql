-- ============================================================================
-- FIX SCRIPT: Sync All Denormalized Engagement Counts
-- ============================================================================
-- Purpose: Update all denormalized counts to match actual counts from tables
-- Created: 2025-12-13
-- Run with: psql -U postgres -d your_database -f fix_engagement_counts.sql
-- 
-- IMPORTANT: This script will update ALL posts. Run diagnose_engagement_counts.sql
--            first to see which posts are affected.
-- ============================================================================

\echo '================================================'
\echo '🔧 FIXING ENGAGEMENT COUNTS'
\echo '================================================'
\echo ''
\echo '⚠️  WARNING: This will update denormalized counts for all posts'
\echo ''

-- Start transaction for safety
BEGIN;

\echo '1️⃣ Creating backup of current counts...'
CREATE TEMP TABLE posts_backup_counts AS
SELECT 
    id,
    likes_count,
    bookmark_count,
    replies_count,
    retweets_count,
    views_count
FROM posts;

\echo '✅ Backup created in temporary table: posts_backup_counts'
\echo ''

-- Fix likes_count
\echo '2️⃣ Syncing likes_count...'
UPDATE posts p
SET likes_count = (
    SELECT COUNT(*)
    FROM likes l
    WHERE l.post_id = p.id
)
WHERE p.is_deleted = false;

\echo '✅ likes_count updated'
\echo ''

-- Fix bookmark_count
\echo '3️⃣ Syncing bookmark_count...'
UPDATE posts p
SET bookmark_count = (
    SELECT COUNT(*)
    FROM bookmarks b
    WHERE b.post_id = p.id
)
WHERE p.is_deleted = false;

\echo '✅ bookmark_count updated'
\echo ''

-- Fix replies_count
\echo '4️⃣ Syncing replies_count...'
UPDATE posts p
SET replies_count = (
    SELECT COUNT(*)
    FROM posts r
    WHERE r.reply_to_id = p.id
    AND r.is_deleted = false
)
WHERE p.is_deleted = false;

\echo '✅ replies_count updated'
\echo ''

-- Fix retweets_count
\echo '5️⃣ Syncing retweets_count...'
UPDATE posts p
SET retweets_count = (
    SELECT COUNT(*)
    FROM retweets rt
    WHERE rt.post_id = p.id
)
WHERE p.is_deleted = false;

\echo '✅ retweets_count updated'
\echo ''

-- Show summary of changes
\echo '6️⃣ Summary of changes:'
\echo '-------------------------------------------'
SELECT 
    'Likes Count Changes' as metric,
    COUNT(*) as posts_affected
FROM posts p
INNER JOIN posts_backup_counts b ON b.id = p.id
WHERE p.likes_count != b.likes_count
UNION ALL
SELECT 
    'Bookmark Count Changes' as metric,
    COUNT(*) as posts_affected
FROM posts p
INNER JOIN posts_backup_counts b ON b.id = p.id
WHERE p.bookmark_count != b.bookmark_count
UNION ALL
SELECT 
    'Replies Count Changes' as metric,
    COUNT(*) as posts_affected
FROM posts p
INNER JOIN posts_backup_counts b ON b.id = p.id
WHERE p.replies_count != b.replies_count
UNION ALL
SELECT 
    'Retweets Count Changes' as metric,
    COUNT(*) as posts_affected
FROM posts p
INNER JOIN posts_backup_counts b ON b.id = p.id
WHERE p.retweets_count != b.retweets_count;

\echo ''
\echo '-------------------------------------------'

-- Show some examples of fixed posts
\echo '7️⃣ Sample of fixed posts (first 10):'
\echo '-------------------------------------------'
SELECT 
    p.id,
    LEFT(p.content, 50) as content_preview,
    b.likes_count as old_likes,
    p.likes_count as new_likes,
    b.bookmark_count as old_bookmarks,
    p.bookmark_count as new_bookmarks
FROM posts p
INNER JOIN posts_backup_counts b ON b.id = p.id
WHERE p.likes_count != b.likes_count 
   OR p.bookmark_count != b.bookmark_count
   OR p.replies_count != b.replies_count
   OR p.retweets_count != b.retweets_count
LIMIT 10;

\echo ''
\echo '================================================'
\echo '✅ FIX COMPLETE - Review the changes above'
\echo '================================================'
\echo ''
\echo '⚠️  IMPORTANT: Transaction is NOT committed yet!'
\echo ''
\echo 'To apply changes: Type COMMIT; and press Enter'
\echo 'To cancel changes: Type ROLLBACK; and press Enter'
\echo ''
\echo 'After committing, refresh your frontend to see updated counts.'
\echo ''

-- Don't auto-commit, let user review and commit manually
-- User should type: COMMIT; or ROLLBACK;
