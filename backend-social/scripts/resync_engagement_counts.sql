-- ========================================
-- RESYNC ENGAGEMENT COUNTS MIGRATION
-- ========================================
-- Purpose: Sync denormalized counts with actual database truth
-- Usage: psql -h localhost -U postgres -d x18_backend -f resync_engagement_counts.sql

BEGIN;

\echo '========================================='
\echo 'RESYNCING ENGAGEMENT COUNTS'
\echo '========================================='
\echo ''

-- Backup current counts before resync (optional, for rollback)
CREATE TEMP TABLE IF NOT EXISTS posts_counts_backup AS
SELECT id, likes_count, replies_count, bookmark_count
FROM posts;

\echo 'Step 1: Resyncing likes_count...'
UPDATE posts p
SET likes_count = (
  SELECT COUNT(*)
  FROM likes l
  WHERE l.post_id = p.id
)
WHERE p.is_deleted = false;

\echo 'Step 2: Resyncing replies_count...'
UPDATE posts p
SET replies_count = (
  SELECT COUNT(*)
  FROM posts c
  WHERE c.reply_to_id = p.id
    AND c.is_deleted = false
)
WHERE p.is_deleted = false;

\echo 'Step 3: Resyncing bookmark_count...'
UPDATE posts p
SET bookmark_count = (
  SELECT COUNT(*)
  FROM bookmarks b
  WHERE b.post_id = p.id
)
WHERE p.is_deleted = false;

\echo ''
\echo 'Resync complete! Verification:'
\echo ''

-- Show changes made
SELECT 
  'LIKES' AS metric,
  COUNT(*) FILTER (WHERE p.likes_count != b.likes_count) AS changed_count,
  SUM(p.likes_count - b.likes_count) AS total_difference
FROM posts p
JOIN posts_counts_backup b ON p.id = b.id
UNION ALL
SELECT 
  'REPLIES' AS metric,
  COUNT(*) FILTER (WHERE p.replies_count != b.replies_count) AS changed_count,
  SUM(p.replies_count - b.replies_count) AS total_difference
FROM posts p
JOIN posts_counts_backup b ON p.id = b.id
UNION ALL
SELECT 
  'BOOKMARKS' AS metric,
  COUNT(*) FILTER (WHERE p.bookmark_count != b.bookmark_count) AS changed_count,
  SUM(p.bookmark_count - b.bookmark_count) AS total_difference
FROM posts p
JOIN posts_counts_backup b ON p.id = b.id;

\echo ''
\echo 'Sample of posts with engagement after resync:'
SELECT 
  p.id,
  p.likes_count,
  p.replies_count,
  p.bookmark_count
FROM posts p
WHERE p.is_deleted = false
  AND (p.likes_count > 0 OR p.replies_count > 0 OR p.bookmark_count > 0)
ORDER BY p.created_at DESC
LIMIT 5;

COMMIT;

\echo ''
\echo '========================================='
\echo 'RESYNC COMPLETED SUCCESSFULLY'
\echo '========================================='
