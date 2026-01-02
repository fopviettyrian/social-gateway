-- Migration: Create reports table for content reporting
-- Created: 2025-12-19
-- Purpose: Allow users to report posts (extensible to comments/users later)

-- Drop existing table if migrating from old schema
DROP TABLE IF EXISTS post_reports CASCADE;

-- Create unified reports table
CREATE TABLE IF NOT EXISTS reports (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    reporter_user_id UUID NOT NULL,
    target_type TEXT NOT NULL,  -- 'post', 'comment', 'user' (extensible)
    target_id UUID NOT NULL,
    reason_code TEXT NOT NULL,  -- spam|scam|harassment|hate|nudity|violence|copyright|other
    reason_text TEXT,
    status TEXT NOT NULL DEFAULT 'pending',  -- pending|reviewed|dismissed|action_taken
    resolved_by UUID,
    resolved_at TIMESTAMPTZ,
    resolution_note TEXT,
    created_at TIMESTAMPTZ DEFAULT NOW(),
    updated_at TIMESTAMPTZ DEFAULT NOW(),
    
    -- Foreign keys
    CONSTRAINT fk_reporter FOREIGN KEY (reporter_user_id) 
        REFERENCES users(id) ON DELETE CASCADE,
    CONSTRAINT fk_resolver FOREIGN KEY (resolved_by) 
        REFERENCES users(id) ON DELETE SET NULL,
    
    -- Constraints
    CONSTRAINT unique_report UNIQUE (reporter_user_id, target_type, target_id),
    CONSTRAINT check_reason_code CHECK (reason_code IN (
        'spam', 'scam', 'harassment', 'hate', 
        'nudity', 'violence', 'copyright', 'other'
    )),
    CONSTRAINT check_status CHECK (status IN (
        'pending', 'reviewed', 'dismissed', 'action_taken'
    ))
);

-- Indexes for performance
CREATE INDEX IF NOT EXISTS idx_reports_target ON reports(target_type, target_id);
CREATE INDEX IF NOT EXISTS idx_reports_status_created ON reports(status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_reports_reporter ON reports(reporter_user_id);

-- Comments
COMMENT ON TABLE reports IS 'Unified content reporting system';
COMMENT ON COLUMN reports.target_type IS 'Type of content being reported (post, comment, user)';
COMMENT ON COLUMN reports.target_id IS 'UUID of the reported content';
COMMENT ON COLUMN reports.reason_code IS 'Standardized reason code for the report';
COMMENT ON COLUMN reports.status IS 'Review status of the report';
COMMENT ON COLUMN reports.resolved_by IS 'Admin user who resolved the report';
