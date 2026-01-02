-- Quick verification of engagement data
-- Check if we have ANY engagement data at all
SELECT 
  (SELECT COUNT(*) FROM likes) AS total_likes,
  (SELECT COUNT(*) FROM bookmarks) AS total_bookmarks,
  (SELECT COUNT(*) FROM posts WHERE reply_to_id IS NOT NULL AND is_deleted = false) AS total_comments,
  (SELECT COUNT(*) FROM posts WHERE is_deleted = false AND reply_to_id IS NULL) AS total_posts;

-- Sample 3 recent posts with their counts
\echo ''
\echo 'Sample of 3 recent posts:'
SELECT 
  p.id,
  LEFT(p.content, 40) || '...' AS content_preview,
  p.likes_count,
  p.replies_count,
  p.bookmark_count,
  p.created_at
FROM posts p
WHERE p.is_deleted = false AND p.reply_to_id IS NULL
ORDER BY p.created_at DESC
LIMIT 3;
