-- Migration: Add access control columns to posts table
-- Description: Adds access_level and reply_policy columns for Phase 3 access control features

-- Add access_level column (free, pay-per-post, subscribers-only, followers-only, premium)
ALTER TABLE posts 
ADD COLUMN IF NOT EXISTS access_level VARCHAR(30) DEFAULT 'free';

-- Add index on access_level for filtering
CREATE INDEX IF NOT EXISTS idx_posts_access_level ON posts(access_level);

-- Add reply_policy column (everyone, following, verified, mentioned)
ALTER TABLE posts 
ADD COLUMN IF NOT EXISTS reply_policy VARCHAR(30) DEFAULT 'everyone';

-- Add index on reply_policy for filtering
CREATE INDEX IF NOT EXISTS idx_posts_reply_policy ON posts(reply_policy);

-- Add comments for documentation
COMMENT ON COLUMN posts.access_level IS 'Access level for post content: free, pay-per-post, subscribers-only, followers-only, premium';
COMMENT ON COLUMN posts.reply_policy IS 'Who can reply to this post: everyone, following, verified, mentioned';
