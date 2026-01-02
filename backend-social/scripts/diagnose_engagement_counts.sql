-- ============================================================================
-- DIAGNOSTIC SCRIPT: Check Denormalized Engagement Counts vs Actual Counts
-- ============================================================================
-- Purpose: Identify posts where denormalized counts don't match actual counts
-- Created: 2025-12-13
-- Run with: psql -U postgres -d your_database -f diagnose_engagement_counts.sql
-- ============================================================================

\echo '================================================'
\echo '🔍 ENGAGEMENT COUNTS DIAGNOSTIC REPORT'
\echo '================================================'
\echo ''

-- 1. Check posts with mismatched likes_count
\echo '1️⃣ LIKES COUNT MISMATCHES'
\echo '-------------------------------------------'
SELECT 
    p.id,
    p.content::text as content_preview,
    p.likes_count as stored_likes_count,
    COUNT(l.id) as actual_likes_count,
    (p.likes_count - COUNT(l.id)) as difference
FROM posts p
LEFT JOIN likes l ON l.post_id = p.id
WHERE p.is_deleted = false
GROUP BY p.id, p.content, p.likes_count
HAVING p.likes_count != COUNT(l.id)
ORDER BY ABS(p.likes_count - COUNT(l.id)) DESC
LIMIT 20;

\echo ''
\echo '-------------------------------------------'

-- 2. Check posts with mismatched bookmark_count
\echo '2️⃣ BOOKMARK COUNT MISMATCHES'
\echo '-------------------------------------------'
SELECT 
    p.id,
    p.content::text as content_preview,
    p.bookmark_count as stored_bookmark_count,
    COUNT(b.id) as actual_bookmark_count,
    (p.bookmark_count - COUNT(b.id)) as difference
FROM posts p
LEFT JOIN bookmarks b ON b.post_id = p.id
WHERE p.is_deleted = false
GROUP BY p.id, p.content, p.bookmark_count
HAVING p.bookmark_count != COUNT(b.id)
ORDER BY ABS(p.bookmark_count - COUNT(b.id)) DESC
LIMIT 20;

\echo ''
\echo '-------------------------------------------'

-- 3. Check posts with mismatched replies_count
\echo '3️⃣ REPLIES COUNT MISMATCHES'
\echo '-------------------------------------------'
SELECT 
    p.id,
    p.content::text as content_preview,
    p.replies_count as stored_replies_count,
    COUNT(r.id) as actual_replies_count,
    (p.replies_count - COUNT(r.id)) as difference
FROM posts p
LEFT JOIN posts r ON r.reply_to_id = p.id AND r.is_deleted = false
WHERE p.is_deleted = false
GROUP BY p.id, p.content, p.replies_count
HAVING p.replies_count != COUNT(r.id)
ORDER BY ABS(p.replies_count - COUNT(r.id)) DESC
LIMIT 20;

\echo ''
\echo '-------------------------------------------'

-- 4. Check posts with mismatched retweets_count
\echo '4️⃣ RETWEETS COUNT MISMATCHES'
\echo '-------------------------------------------'
SELECT 
    p.id,
    p.content::text as content_preview,
    p.retweets_count as stored_retweets_count,
    COUNT(rt.id) as actual_retweets_count,
    (p.retweets_count - COUNT(rt.id)) as difference
FROM posts p
LEFT JOIN retweets rt ON rt.post_id = p.id
WHERE p.is_deleted = false
GROUP BY p.id, p.content, p.retweets_count
HAVING p.retweets_count != COUNT(rt.id)
ORDER BY ABS(p.retweets_count - COUNT(rt.id)) DESC
LIMIT 20;

\echo ''
\echo '-------------------------------------------'

-- 5. Summary statistics
\echo '5️⃣ SUMMARY STATISTICS'
\echo '-------------------------------------------'
SELECT 
    'Total Posts' as metric,
    COUNT(*) as count
FROM posts
WHERE is_deleted = false
UNION ALL
SELECT 
    'Posts with Wrong Likes Count' as metric,
    COUNT(*) as count
FROM (
    SELECT p.id
    FROM posts p
    LEFT JOIN likes l ON l.post_id = p.id
    WHERE p.is_deleted = false
    GROUP BY p.id, p.likes_count
    HAVING p.likes_count != COUNT(l.id)
) as wrong_likes
UNION ALL
SELECT 
    'Posts with Wrong Bookmark Count' as metric,
    COUNT(*) as count
FROM (
    SELECT p.id
    FROM posts p
    LEFT JOIN bookmarks b ON b.post_id = p.id
    WHERE p.is_deleted = false
    GROUP BY p.id, p.bookmark_count
    HAVING p.bookmark_count != COUNT(b.id)
) as wrong_bookmarks
UNION ALL
SELECT 
    'Posts with Wrong Replies Count' as metric,
    COUNT(*) as count
FROM (
    SELECT p.id
    FROM posts p
    LEFT JOIN posts r ON r.reply_to_id = p.id AND r.is_deleted = false
    WHERE p.is_deleted = false
    GROUP BY p.id, p.replies_count
    HAVING p.replies_count != COUNT(r.id)
) as wrong_replies
UNION ALL
SELECT 
    'Posts with Wrong Retweets Count' as metric,
    COUNT(*) as count
FROM (
    SELECT p.id
    FROM posts p
    LEFT JOIN retweets rt ON rt.post_id = p.id
    WHERE p.is_deleted = false
    GROUP BY p.id, p.retweets_count
    HAVING p.retweets_count != COUNT(rt.id)
) as wrong_retweets;

\echo ''
\echo '================================================'
\echo '✅ DIAGNOSTIC COMPLETE'
\echo '================================================'
\echo ''
\echo 'If you see mismatches above, run fix_engagement_counts.sql to sync them.'
\echo ''
