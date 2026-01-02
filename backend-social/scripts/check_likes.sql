-- Check likes for specific post
-- Post ID: ac97c2d5-3d8e-4df4-91d3-c9aa909fea32

-- 1. Check all likes for this post
SELECT 
    l.id as like_id,
    l.user_id,
    l.post_id,
    u.username,
    u.display_name,
    l.created_at
FROM likes l
LEFT JOIN users u ON l.user_id = u.id
WHERE l.post_id = 'ac97c2d5-3d8e-4df4-91d3-c9aa909fea32'
ORDER BY l.created_at DESC;

-- 2. Check the post's likes_count
SELECT 
    id,
    content,
    likes_count,
    user_id,
    created_at
FROM posts
WHERE id = 'ac97c2d5-3d8e-4df4-91d3-c9aa909fea32';

-- 3. Get current authenticated user info (you'll need to replace with your actual user_id)
-- Find your user_id first:
SELECT id, username, email FROM users ORDER BY created_at DESC LIMIT 5;

-- 4. Then check if YOUR user has liked this post (replace <YOUR_USER_ID> with actual UUID):
-- SELECT * FROM likes 
-- WHERE user_id = '<YOUR_USER_ID>' 
-- AND post_id = 'ac97c2d5-3d8e-4df4-91d3-c9aa909fea32';
