-- Migration 057: Add edited_at column to posts table
-- This tracks when a post was last edited (content change)

-- Add edited_at column (nullable - NULL means never edited)
ALTER TABLE posts 
ADD COLUMN edited_at TIMESTAMPTZ;

-- Add index for performance when querying edited posts
CREATE INDEX idx_posts_edited_at ON posts(edited_at) 
WHERE edited_at IS NOT NULL;

-- Add comment for documentation
COMMENT ON COLUMN posts.edited_at IS 'Timestamp of last content edit (NULL if never edited)';
