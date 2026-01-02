-- Migration 048: Create post_updates table for TradingView-style timeline updates
-- Date: 2025-12-26
-- Related: PostUpdate model in post_update.go

-- Create post_updates table to track timeline updates for posts
CREATE TABLE IF NOT EXISTS post_updates (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    post_id UUID NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title TEXT NOT NULL,
    content TEXT,
    update_type TEXT DEFAULT 'status',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Indexes for performance
CREATE INDEX IF NOT EXISTS idx_post_updates ON post_updates(post_id);
CREATE INDEX IF NOT EXISTS idx_post_updates_user_id ON post_updates(user_id);
CREATE INDEX IF NOT EXISTS idx_post_updates_created_at ON post_updates(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_post_updates_type ON post_updates(update_type);

-- Comments for documentation
COMMENT ON TABLE post_updates IS 'Timeline updates for posts (TradingView-style)';
COMMENT ON COLUMN post_updates.post_id IS 'Post being updated';
COMMENT ON COLUMN post_updates.user_id IS 'User who created the update';
COMMENT ON COLUMN post_updates.title IS 'Title of the update';
COMMENT ON COLUMN post_updates.content IS 'Content of the update (optional)';
COMMENT ON COLUMN post_updates.update_type IS 'Type of update (status, analysis, etc.)';
