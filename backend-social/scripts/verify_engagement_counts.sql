-- ========================================
-- ENGAGEMENT COUNTS VERIFICATION SCRIPT
-- ========================================
-- Purpose: Verify denormalized counts vs actual database truth
-- Usage: psql -h localhost -U postgres -d x18_backend -f verify_engagement_counts.sql

\echo '========================================='
\echo 'ENGAGEMENT COUNTS VERIFICATION'
\echo '========================================='
\echo ''

-- 1. Find posts with actual engagement
\echo '1. Posts with ACTUAL engagement (from likes/bookmarks/comments tables):'
\echo '---'
SELECT 
  p.id,
  p.content LIKE '%' AS has_content,
  p.created_at,
  -- Denormalized counts (from posts table)
  p.likes_count AS denorm_likes,
  p.replies_count AS denorm_replies,
  p.bookmark_count AS denorm_bookmarks,
  -- Actual counts (from engagement tables)
  (SELECT COUNT(*) FROM likes l WHERE l.post_id = p.id) AS actual_likes,
  (SELECT COUNT(*) FROM posts c WHERE c.reply_to_id = p.id AND c.is_deleted = false) AS actual_replies,
  (SELECT COUNT(*) FROM bookmarks b WHERE b.post_id = p.id) AS actual_bookmarks,
  -- Mismatch detection
  CASE 
    WHEN p.likes_count != (SELECT COUNT(*) FROM likes l WHERE l.post_id = p.id) THEN '❌ LIKES'
    ELSE '✅'
  END AS likes_status,
  CASE 
    WHEN p.replies_count != (SELECT COUNT(*) FROM posts c WHERE c.reply_to_id = p.id AND c.is_deleted = false) THEN '❌ REPLIES'
    ELSE '✅'
  END AS replies_status,
  CASE 
    WHEN p.bookmark_count != (SELECT COUNT(*) FROM bookmarks b WHERE b.post_id = p.id) THEN '❌ BOOKMARKS'
    ELSE '✅'
  END AS bookmarks_status
FROM posts p
WHERE p.is_deleted = false
  AND p.reply_to_id IS NULL  -- Only root posts (not comments)
  AND (
    (SELECT COUNT(*) FROM likes l WHERE l.post_id = p.id) > 0
    OR (SELECT COUNT(*) FROM posts c WHERE c.reply_to_id = p.id AND c.is_deleted = false) > 0
    OR (SELECT COUNT(*) FROM bookmarks b WHERE b.post_id = p.id) > 0
  )
ORDER BY p.created_at DESC
LIMIT 10;

\echo ''
\echo ''
\echo '2. MISMATCH SUMMARY (posts where denormalized != actual):'
\echo '---'

SELECT 
  COUNT(*) FILTER (WHERE p.likes_count != (SELECT COUNT(*) FROM likes l WHERE l.post_id = p.id)) AS likes_mismatch_count,
  COUNT(*) FILTER (WHERE p.replies_count != (SELECT COUNT(*) FROM posts c WHERE c.reply_to_id = p.id AND c.is_deleted = false)) AS replies_mismatch_count,
  COUNT(*) FILTER (WHERE p.bookmark_count != (SELECT COUNT(*) FROM bookmarks b WHERE b.post_id = p.id)) AS bookmarks_mismatch_count,
  COUNT(*) AS total_posts
FROM posts p
WHERE p.is_deleted = false;

\echo ''
\echo ''
\echo '3. Sample post for detailed inspection:'
\echo '---'

-- Get the first post with engagement
WITH sample_post AS (
  SELECT p.id
  FROM posts p
  WHERE p.is_deleted = false
    AND p.reply_to_id IS NULL
    AND (
      (SELECT COUNT(*) FROM likes l WHERE l.post_id = p.id) > 0
      OR (SELECT COUNT(*) FROM posts c WHERE c.reply_to_id = p.id AND c.is_deleted = false) > 0
      OR (SELECT COUNT(*) FROM bookmarks b WHERE b.post_id = p.id) > 0
    )
  ORDER BY p.created_at DESC
  LIMIT 1
)
SELECT 
  p.id AS post_id,
  LEFT(p.content, 50) || '...' AS content_preview,
  u.username AS author,
  p.likes_count AS denormalized_likes,
  p.replies_count AS denormalized_replies,
  p.bookmark_count AS denormalized_bookmarks,
  (SELECT COUNT(*) FROM likes l WHERE l.post_id = p.id) AS actual_likes,
  (SELECT COUNT(*) FROM posts c WHERE c.reply_to_id = p.id AND c.is_deleted = false) AS actual_replies,
  (SELECT COUNT(*) FROM bookmarks b WHERE b.post_id = p.id) AS actual_bookmarks
FROM posts p
JOIN users u ON p.user_id = u.id
WHERE p.id = (SELECT id FROM sample_post);

\echo ''
\echo ''
\echo '4. Check if we have ANY engagement data at all:'
\echo '---'

SELECT 
  (SELECT COUNT(*) FROM likes) AS total_likes,
  (SELECT COUNT(*) FROM bookmarks) AS total_bookmarks,
  (SELECT COUNT(*) FROM posts WHERE reply_to_id IS NOT NULL AND is_deleted = false) AS total_comments;

\echo ''
\echo '========================================='
\echo 'END OF VERIFICATION'
\echo '========================================='
