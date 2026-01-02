-- Migration: Add bookmark_count column to posts table
-- Created: 2025-12-11

-- Add bookmark_count column
ALTER TABLE posts 
ADD COLUMN IF NOT EXISTS bookmark_count INT DEFAULT 0;

-- Create index for better query performance
CREATE INDEX IF NOT EXISTS idx_posts_bookmark_count ON posts(bookmark_count);

-- Update existing posts with current bookmark counts
UPDATE posts p 
SET bookmark_count = (
    SELECT COUNT(*) 
    FROM bookmarks b 
    WHERE b.post_id = p.id
)
WHERE EXISTS (
    SELECT 1 
    FROM bookmarks b 
    WHERE b.post_id = p.id
);

-- Add comment to column
COMMENT ON COLUMN posts.bookmark_count IS 'Denormalized count of bookmarks for this post';
