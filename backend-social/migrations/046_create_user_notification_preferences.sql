-- Migration 046: Create user_notification_preferences table
-- This table stores user preferences for various notification types
-- Primary key is user_id (references users table)
-- Table was missing, causing "Database error occurred" in GET /api/notification-preferences

CREATE TABLE IF NOT EXISTS user_notification_preferences (
    user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    
    -- Social notifications (enabled by default)
    new_followers BOOLEAN NOT NULL DEFAULT true,
    mentions BOOLEAN NOT NULL DEFAULT true,
    replies BOOLEAN NOT NULL DEFAULT true,
    reposts BOOLEAN NOT NULL DEFAULT true,
    likes BOOLEAN NOT NULL DEFAULT true,
    
    -- Content notifications
    new_posts_from_following BOOLEAN NOT NULL DEFAULT false,  -- Can be noisy
    post_recommendations BOOLEAN NOT NULL DEFAULT true,
    
    -- System notifications
    account_updates BOOLEAN NOT NULL DEFAULT true,
    security_alerts BOOLEAN NOT NULL DEFAULT true,
    product_updates BOOLEAN NOT NULL DEFAULT false,
    
    -- Financial notifications
    payment_received BOOLEAN NOT NULL DEFAULT true,
    subscription_renewal BOOLEAN NOT NULL DEFAULT true,
    payout_completed BOOLEAN NOT NULL DEFAULT true,
    
    -- Timestamps
    created_at TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP NOT NULL DEFAULT NOW()
);

-- Index for faster lookups (optional but recommended)
CREATE INDEX IF NOT EXISTS idx_user_notification_preferences_user_id 
ON user_notification_preferences(user_id);

-- Add comment to document the table
COMMENT ON TABLE user_notification_preferences IS 'Stores user notification preferences for various notification types (social, content, system, financial)';
