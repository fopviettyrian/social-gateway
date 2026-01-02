-- Migration: Add news_id to posts table for news comments support
-- This allows posts to be comments on news articles (similar to post comments)
-- Uses same threading logic: reply_to_id, root_post_id

-- Add news_id column (nullable, references news table)
ALTER TABLE posts ADD COLUMN IF NOT EXISTS news_id UUID REFERENCES news(id) ON DELETE CASCADE;

-- Create index for efficient news comment queries
CREATE INDEX IF NOT EXISTS idx_posts_news_id ON posts(news_id);

-- Comments on news articles:
-- - news_id = UUID of news article
-- - reply_to_id = NULL for root comments, parent_comment_id for replies
-- - root_post_id = root_comment_id for threaded replies (same as posts)
