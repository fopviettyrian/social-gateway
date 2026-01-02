-- Create post_views table for tracking unique views
CREATE TABLE IF NOT EXISTS post_views (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID,
    post_id UUID NOT NULL,
    ip_address VARCHAR(45),
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    
    CONSTRAINT fk_post_views_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
    CONSTRAINT fk_post_views_post FOREIGN KEY (post_id) REFERENCES posts(id) ON DELETE CASCADE
);

-- Create indexes
CREATE INDEX IF NOT EXISTS idx_user_views ON post_views(user_id);
CREATE INDEX IF NOT EXISTS idx_post_views ON post_views(post_id);

-- Create unique constraint: one view per user per post
-- For authenticated users: unique on (user_id, post_id)
-- For anonymous users: we'll handle in application logic with IP
CREATE UNIQUE INDEX IF NOT EXISTS idx_view_unique ON post_views(user_id, post_id) WHERE user_id IS NOT NULL;

-- Add comment
COMMENT ON TABLE post_views IS 'Tracks unique views of posts by users';
