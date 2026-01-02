-- ========================================
-- SEED TEST ENGAGEMENT DATA
-- ========================================
-- Purpose: Create test data for debugging engagement counts
-- Usage: psql -h localhost -U postgres -d x18_backend -f seed_test_engagement_data.sql

BEGIN;

\echo '========================================='
\echo 'SEEDING TEST ENGAGEMENT DATA'
\echo '========================================='
\echo ''

-- Get or create test users
DO $$
DECLARE
  test_user1_id UUID;
  test_user2_id UUID;
  test_post_id UUID;
  test_comment1_id UUID;
  test_comment2_id UUID;
BEGIN
  -- Check if test users exist, if not create them
  SELECT id INTO test_user1_id FROM users WHERE username = 'test_user_1' LIMIT 1;
  IF test_user1_id IS NULL THEN
    INSERT INTO users (id, username, email, display_name, password_hash, created_at, updated_at)
    VALUES (gen_random_uuid(), 'test_user_1', 'test1@example.com', 'Test User 1', '$2a$10$dummy', NOW(), NOW())
    RETURNING id INTO test_user1_id;
    RAISE NOTICE 'Created test_user_1: %', test_user1_id;
  ELSE
    RAISE NOTICE 'Using existing test_user_1: %', test_user1_id;
  END IF;

  SELECT id INTO test_user2_id FROM users WHERE username = 'test_user_2' LIMIT 1;
  IF test_user2_id IS NULL THEN
    INSERT INTO users (id, username, email, display_name, password_hash, created_at, updated_at)
    VALUES (gen_random_uuid(), 'test_user_2', 'test2@example.com', 'Test User 2', '$2a$10$dummy', NOW(), NOW())
    RETURNING id INTO test_user2_id;
    RAISE NOTICE 'Created test_user_2: %', test_user2_id;
  ELSE
    RAISE NOTICE 'Using existing test_user_2: %', test_user2_id;
  END IF;

  -- Create a test post
  INSERT INTO posts (id, user_id, content, visibility, created_at, updated_at, is_deleted, likes_count, replies_count, bookmark_count)
  VALUES (gen_random_uuid(), test_user1_id, 'This is a test post to verify engagement counts work correctly. #test', 'public', NOW(), NOW(), false, 0, 0, 0)
  RETURNING id INTO test_post_id;
  RAISE NOTICE 'Created test post: %', test_post_id;

  -- Add 3 likes from different users (including test_user1 and test_user2)
  INSERT INTO likes (id, user_id, post_id, created_at)
  VALUES 
    (gen_random_uuid(), test_user1_id, test_post_id, NOW()),
    (gen_random_uuid(), test_user2_id, test_post_id, NOW()),
    (gen_random_uuid(), (SELECT id FROM users WHERE id != test_user1_id AND id != test_user2_id LIMIT 1), test_post_id, NOW())
  ON CONFLICT DO NOTHING;
  RAISE NOTICE 'Added 3 likes to test post';

  -- Add 2 comments
  INSERT INTO posts (id, user_id, content, visibility, reply_to_id, root_post_id, created_at, updated_at, is_deleted)
  VALUES (gen_random_uuid(), test_user2_id, 'Great post! This is a test comment.', 'public', test_post_id, test_post_id, NOW(), NOW(), false)
  RETURNING id INTO test_comment1_id;
  RAISE NOTICE 'Created comment 1: %', test_comment1_id;

  INSERT INTO posts (id, user_id, content, visibility, reply_to_id, root_post_id, created_at, updated_at, is_deleted)
  VALUES (gen_random_uuid(), test_user1_id, 'Thanks for your comment! This is another test comment.', 'public', test_post_id, test_post_id, NOW(), NOW(), false)
  RETURNING id INTO test_comment2_id;
  RAISE NOTICE 'Created comment 2: %', test_comment2_id;

  -- Add 2 bookmarks
  INSERT INTO bookmarks (id, user_id, post_id, created_at)
  VALUES 
    (gen_random_uuid(), test_user1_id, test_post_id, NOW()),
    (gen_random_uuid(), test_user2_id, test_post_id, NOW())
  ON CONFLICT DO NOTHING;
  RAISE NOTICE 'Added 2 bookmarks to test post';

  -- Update denormalized counts (this is what should happen automatically)
  UPDATE posts 
  SET 
    likes_count = (SELECT COUNT(*) FROM likes WHERE post_id = test_post_id),
    replies_count = (SELECT COUNT(*) FROM posts WHERE reply_to_id = test_post_id AND is_deleted = false),
    bookmark_count = (SELECT COUNT(*) FROM bookmarks WHERE post_id = test_post_id)
  WHERE id = test_post_id;
  RAISE NOTICE 'Updated denormalized counts on test post';

  -- Display the created data
  RAISE NOTICE '';
  RAISE NOTICE '========================================';
  RAISE NOTICE 'TEST DATA CREATED SUCCESSFULLY';
  RAISE NOTICE '========================================';
  RAISE NOTICE 'Post ID: %', test_post_id;
  RAISE NOTICE 'Test User 1 ID: % (liked + bookmarked)', test_user1_id;
  RAISE NOTICE 'Test User 2 ID: % (liked + bookmarked + commented)', test_user2_id;
  RAISE NOTICE '';
  RAISE NOTICE 'Expected counts:';
  RAISE NOTICE '  - Likes: 3 (user1, user2, + 1 other)';
  RAISE NOTICE '  - Comments: 2';
  RAISE NOTICE '  - Bookmarks: 2';
  RAISE NOTICE '';
  RAISE NOTICE 'For user1 (test_user_1):';
  RAISE NOTICE '  - isLiked: true';
  RAISE NOTICE '  - isBookmarked: true';
  RAISE NOTICE '';
  RAISE NOTICE 'For user2 (test_user_2):';
  RAISE NOTICE '  - isLiked: true';
  RAISE NOTICE '  - isBookmarked: true';
  RAISE NOTICE '========================================';

END $$;

-- Show summary
\echo ''
\echo 'Verification of created test data:'
\echo ''

SELECT 
  p.id AS post_id,
  LEFT(p.content, 60) AS content,
  p.likes_count,
  p.replies_count,
  p.bookmark_count,
  (SELECT COUNT(*) FROM likes WHERE post_id = p.id) AS actual_likes,
  (SELECT COUNT(*) FROM posts WHERE reply_to_id = p.id AND is_deleted = false) AS actual_comments,
  (SELECT COUNT(*) FROM bookmarks WHERE post_id = p.id) AS actual_bookmarks
FROM posts p
WHERE p.content LIKE '%test post to verify engagement%'
ORDER BY p.created_at DESC
LIMIT 1;

COMMIT;

\echo ''
\echo '========================================='
\echo 'You can now test the feed endpoint with:'
\echo 'curl http://localhost:8080/api/timeline/explore?limit=5'
\echo '========================================='
