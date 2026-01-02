-- Migration: Create post_updates table for TradingView-style post timeline
-- Created: 2025-12-19

-- Create post_updates table
CREATE TABLE IF NOT EXISTS post_updates (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    post_id UUID NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title TEXT NOT NULL,
    content TEXT,
    update_type TEXT DEFAULT 'status',
    created_at TIMESTAMPTZ DEFAULT NOW(),
    updated_at TIMESTAMPTZ DEFAULT NOW()
);

-- Create indexes for performance
CREATE INDEX IF NOT EXISTS idx_post_updates_post_created ON post_updates(post_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_post_updates_user ON post_updates(user_id);

-- Add comments
COMMENT ON TABLE post_updates IS 'Timeline updates for posts (TradingView-style)';
COMMENT ON COLUMN post_updates.post_id IS 'ID of the post this update belongs to';
COMMENT ON COLUMN post_updates.user_id IS 'ID of the user who created the update (should match post owner)';
COMMENT ON COLUMN post_updates.title IS 'Update title (e.g., "Trade active", "Target reached")';
COMMENT ON COLUMN post_updates.content IS 'Optional detailed content for the update';
COMMENT ON COLUMN post_updates.update_type IS 'Type of update: status, trade_active, trade_closed, target_reached, etc.';
