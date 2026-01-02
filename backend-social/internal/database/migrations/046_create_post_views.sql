-- Migration 046: Create post_views table for view counter functionality
-- Date: 2025-12-26
-- Related: View Counter API in posts.go

-- Create post_views table to track unique post views
CREATE TABLE IF NOT EXISTS post_views (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    post_id UUID NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    ip_address VARCHAR(45),
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    
    -- Unique constraint to prevent duplicate views from same user OR same IP
    CONSTRAINT unique_user_post_view UNIQUE (user_id, post_id)
);

-- Indexes for performance
CREATE INDEX IF NOT EXISTS idx_post_views_post_id ON post_views(post_id);
CREATE INDEX IF NOT EXISTS idx_post_views_user_id ON post_views(user_id) WHERE user_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_post_views_created_at ON post_views(created_at DESC);

-- Add views_count column to posts table if not exists
ALTER TABLE posts ADD COLUMN IF NOT EXISTS views_count INTEGER DEFAULT 0;

-- Create index on views_count for sorting by popularity
CREATE INDEX IF NOT EXISTS idx_posts_views_count ON posts(views_count DESC);

-- Comments for documentation
COMMENT ON TABLE post_views IS 'Tracks unique views of posts by users or IP addresses';
COMMENT ON COLUMN post_views.user_id IS 'User who viewed the post (NULL for anonymous)';
COMMENT ON COLUMN post_views.post_id IS 'Post that was viewed';
COMMENT ON COLUMN post_views.ip_address IS 'IP address for anonymous view tracking';
COMMENT ON COLUMN posts.views_count IS 'Cached count of unique views (denormalized for performance)';
