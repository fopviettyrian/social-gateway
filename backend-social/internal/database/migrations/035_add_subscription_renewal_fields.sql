-- Migration 035: Add subscription renewal fields
-- Description: Adds fields needed for automatic subscription renewal

-- Add auto_renew flag (default true for new subscriptions)
ALTER TABLE subscriptions 
ADD COLUMN IF NOT EXISTS auto_renew BOOLEAN DEFAULT true NOT NULL;

-- Add renewal_attempts counter (tracks failed renewal attempts)
ALTER TABLE subscriptions 
ADD COLUMN IF NOT EXISTS renewal_attempts INTEGER DEFAULT 0 NOT NULL;

-- Add cancellation_reason (stores reason when subscription is cancelled)
ALTER TABLE subscriptions 
ADD COLUMN IF NOT EXISTS cancellation_reason TEXT;

-- Add cancelled_at timestamp (records when subscription was cancelled)
ALTER TABLE subscriptions 
ADD COLUMN IF NOT EXISTS cancelled_at TIMESTAMP;

-- Create index on status and current_period_end for renewal job queries
CREATE INDEX IF NOT EXISTS idx_subscriptions_renewal 
ON subscriptions(status, current_period_end) 
WHERE status = 'active' AND auto_renew = true;

-- Add comment
COMMENT ON COLUMN subscriptions.auto_renew IS 'Whether subscription should automatically renew';
COMMENT ON COLUMN subscriptions.renewal_attempts IS 'Number of failed renewal attempts';
COMMENT ON COLUMN subscriptions.cancellation_reason IS 'Reason for subscription cancellation';
COMMENT ON COLUMN subscriptions.cancelled_at IS 'Timestamp when subscription was cancelled';
