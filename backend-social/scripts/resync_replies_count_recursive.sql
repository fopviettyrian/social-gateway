-- ============================================
-- RESYNC REPLIES_COUNT FOR ALL POSTS
-- Counts ALL replies (direct + nested) recursively
-- ============================================

\echo ''
\echo '=================================================='
\echo '🔄 RESYNC REPLIES_COUNT (RECURSIVE)'
\echo '=================================================='
\echo ''

-- Step 1: Create temporary function to count all replies recursively
\echo '📊 Step 1: Creating recursive count function...'

CREATE OR REPLACE FUNCTION count_all_replies(post_uuid UUID) 
RETURNS INTEGER AS $$
DECLARE
    total_count INTEGER := 0;
    direct_count INTEGER := 0;
    nested_count INTEGER := 0;
    reply_record RECORD;
BEGIN
    -- Count direct replies (not deleted, not news comments)
    SELECT COUNT(*) INTO direct_count
    FROM posts 
    WHERE reply_to_id = post_uuid 
    AND (is_deleted = FALSE OR is_deleted IS NULL)
    AND news_id IS NULL;
    
    total_count := direct_count;
    
    -- Recursively count nested replies
    FOR reply_record IN 
        SELECT id FROM posts 
        WHERE reply_to_id = post_uuid 
        AND (is_deleted = FALSE OR is_deleted IS NULL)
        AND news_id IS NULL
    LOOP
        nested_count := count_all_replies(reply_record.id);
        total_count := total_count + nested_count;
    END LOOP;
    
    RETURN total_count;
END;
$$ LANGUAGE plpgsql;

\echo '✅ Function created'
\echo ''

-- Step 2: Backup current counts
\echo '📦 Step 2: Backing up current replies_count...'

DROP TABLE IF EXISTS replies_count_backup;
CREATE TEMP TABLE replies_count_backup AS
SELECT id, replies_count, created_at, content
FROM posts
WHERE (is_deleted = FALSE OR is_deleted IS NULL);

\echo '✅ Backup created'
\echo ''

-- Step 3: Show posts with potentially wrong counts
\echo '🔍 Step 3: Posts with potentially incorrect replies_count:'
\echo ''

SELECT 
    p.id,
    p.replies_count AS current_count,
    count_all_replies(p.id) AS correct_count,
    (count_all_replies(p.id) - p.replies_count) AS difference,
    LEFT(p.content, 50) AS preview
FROM posts p
WHERE p.reply_to_id IS NULL  -- Only root posts
AND (p.is_deleted = FALSE OR p.is_deleted IS NULL)
AND p.news_id IS NULL
AND p.replies_count != count_all_replies(p.id)
ORDER BY ABS(count_all_replies(p.id) - p.replies_count) DESC
LIMIT 20;

\echo ''

-- Step 4: Update all posts with correct recursive count
\echo '🔄 Step 4: Updating replies_count for all posts...'
\echo ''

UPDATE posts p
SET replies_count = count_all_replies(p.id)
WHERE (p.is_deleted = FALSE OR p.is_deleted IS NULL)
AND p.news_id IS NULL;

\echo '✅ Updates applied'
\echo ''

-- Step 5: Show summary of changes
\echo '📊 Step 5: Summary of changes:'
\echo ''

SELECT 
    'TOTAL POSTS CHECKED' AS metric,
    COUNT(*) AS count
FROM posts p
WHERE (p.is_deleted = FALSE OR p.is_deleted IS NULL)
AND p.news_id IS NULL

UNION ALL

SELECT 
    'POSTS WITH CHANGES' AS metric,
    COUNT(*) AS count
FROM posts p
INNER JOIN replies_count_backup b ON b.id = p.id
WHERE p.replies_count != b.replies_count

UNION ALL

SELECT 
    'INCREASED COUNT' AS metric,
    COUNT(*) AS count
FROM posts p
INNER JOIN replies_count_backup b ON b.id = p.id
WHERE p.replies_count > b.replies_count

UNION ALL

SELECT 
    'DECREASED COUNT' AS metric,
    COUNT(*) AS count
FROM posts p
INNER JOIN replies_count_backup b ON b.id = p.id
WHERE p.replies_count < b.replies_count;

\echo ''

-- Step 6: Show top changed posts
\echo '📋 Step 6: Top 10 posts with biggest changes:'
\echo ''

SELECT 
    p.id,
    b.replies_count AS old_count,
    p.replies_count AS new_count,
    (p.replies_count - b.replies_count) AS difference,
    LEFT(p.content, 60) AS preview
FROM posts p
INNER JOIN replies_count_backup b ON b.id = p.id
WHERE p.replies_count != b.replies_count
ORDER BY ABS(p.replies_count - b.replies_count) DESC
LIMIT 10;

\echo ''

-- Step 7: Verify specific post if provided
\echo '🔍 Step 7: Verify specific post (9fe502fc-8070-467a-aad9-98fac5432fdb):'
\echo ''

SELECT 
    p.id,
    p.replies_count AS current_count,
    count_all_replies(p.id) AS verified_count,
    (SELECT COUNT(*) FROM posts WHERE reply_to_id = p.id AND (is_deleted = FALSE OR is_deleted IS NULL)) AS direct_replies,
    LEFT(p.content, 50) AS preview
FROM posts p
WHERE p.id = '9fe502fc-8070-467a-aad9-98fac5432fdb';

\echo ''

-- Step 8: Show tree structure of replies for that post
\echo '🌳 Step 8: Reply tree structure for that post:'
\echo ''

WITH RECURSIVE reply_tree AS (
    -- Direct replies
    SELECT 
        id,
        reply_to_id,
        content,
        1 AS depth,
        ARRAY[id] AS path
    FROM posts
    WHERE reply_to_id = '9fe502fc-8070-467a-aad9-98fac5432fdb'
    AND (is_deleted = FALSE OR is_deleted IS NULL)
    
    UNION ALL
    
    -- Nested replies
    SELECT 
        p.id,
        p.reply_to_id,
        p.content,
        rt.depth + 1,
        rt.path || p.id
    FROM posts p
    INNER JOIN reply_tree rt ON p.reply_to_id = rt.id
    WHERE (p.is_deleted = FALSE OR p.is_deleted IS NULL)
)
SELECT 
    REPEAT('  ', depth - 1) || '└─ ' || LEFT(content, 40) AS tree_structure,
    id,
    depth,
    reply_to_id
FROM reply_tree
ORDER BY path;

\echo ''

-- Step 9: Cleanup
\echo '🧹 Step 9: Cleaning up...'

DROP FUNCTION IF EXISTS count_all_replies(UUID);
DROP TABLE IF EXISTS replies_count_backup;

\echo '✅ Cleanup complete'
\echo ''
\echo '=================================================='
\echo '✅ RESYNC COMPLETE'
\echo '=================================================='
\echo ''
\echo '💡 TIP: If counts are still wrong, check:'
\echo '   1. Are there deleted posts that should be excluded?'
\echo '   2. Are there news comments mixed in?'
\echo '   3. Run: SELECT * FROM posts WHERE id = ''YOUR_POST_ID'''
\echo ''
