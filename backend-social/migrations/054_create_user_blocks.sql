-- Migration: Create user_blocks table for blocking functionality
-- Created: 2025-12-18
-- Purpose: Allow users to block other users (bi-directional blocking)

-- Create user_blocks table
CREATE TABLE IF NOT EXISTS user_blocks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    blocker_id UUID NOT NULL,
    blocked_id UUID NOT NULL,
    created_at TIMESTAMPTZ DEFAULT NOW(),
    
    -- Foreign keys with CASCADE delete
    CONSTRAINT fk_blocker FOREIGN KEY (blocker_id) 
        REFERENCES users(id) ON DELETE CASCADE,
    CONSTRAINT fk_blocked FOREIGN KEY (blocked_id) 
        REFERENCES users(id) ON DELETE CASCADE,
    
    -- Unique constraint: one user can only block another user once
    CONSTRAINT unique_block UNIQUE (blocker_id, blocked_id),
    
    -- Check constraint: user cannot block themselves
    CONSTRAINT no_self_block CHECK (blocker_id != blocked_id)
);

-- Create indexes for query performance
CREATE INDEX IF NOT EXISTS idx_blocker ON user_blocks(blocker_id);
CREATE INDEX IF NOT EXISTS idx_blocked ON user_blocks(blocked_id);

-- Add comment to table
COMMENT ON TABLE user_blocks IS 'Stores user blocking relationships';
COMMENT ON COLUMN user_blocks.blocker_id IS 'User who initiated the block';
COMMENT ON COLUMN user_blocks.blocked_id IS 'User who is being blocked';
