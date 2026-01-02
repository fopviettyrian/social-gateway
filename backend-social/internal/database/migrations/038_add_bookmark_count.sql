-- Migration 038: Add bookmark_count to posts
-- Description: Track number of users who bookmarked each post

-- Add bookmark_count column to posts table
ALTER TABLE posts 
ADD COLUMN IF NOT EXISTS bookmark_count BIGINT DEFAULT 0;

-- Create index for sorting by popularity
CREATE INDEX IF NOT EXISTS idx_posts_bookmark_count ON posts(bookmark_count DESC);

-- Update existing posts with current bookmark counts
UPDATE posts p
SET bookmark_count = (
    SELECT COUNT(*) 
    FROM bookmarks b 
    WHERE b.post_id = p.id
);

-- Comment
COMMENT ON COLUMN posts.bookmark_count IS 'Number of users who bookmarked this post';
