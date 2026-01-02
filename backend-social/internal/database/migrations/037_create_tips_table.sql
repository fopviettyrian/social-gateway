-- Create tips/donations table
CREATE TABLE IF NOT EXISTS tips (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    sender_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    recipient_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    amount_cents INTEGER NOT NULL CHECK (amount_cents > 0),
    message TEXT,
    stripe_payment_intent_id VARCHAR(255),
    stripe_charge_id VARCHAR(255),
    payment_method_id UUID REFERENCES payment_methods(id) ON DELETE SET NULL,
    status VARCHAR(50) NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'succeeded', 'failed', 'refunded')),
    created_at TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP NOT NULL DEFAULT NOW(),
    
    CONSTRAINT no_self_tipping CHECK (sender_id != recipient_id)
);

-- Indexes
CREATE INDEX idx_tips_sender ON tips(sender_id);
CREATE INDEX idx_tips_recipient ON tips(recipient_id);
CREATE INDEX idx_tips_status ON tips(status);
CREATE INDEX idx_tips_created_at ON tips(created_at DESC);
CREATE INDEX idx_tips_stripe_payment_intent ON tips(stripe_payment_intent_id);

-- Add tip notification type
ALTER TABLE notifications ADD COLUMN IF NOT EXISTS tip_id UUID REFERENCES tips(id) ON DELETE CASCADE;
CREATE INDEX IF NOT EXISTS idx_notifications_tip ON notifications(tip_id);

COMMENT ON TABLE tips IS 'Stores user tips/donations with optional messages';
COMMENT ON COLUMN tips.amount_cents IS 'Tip amount in cents (e.g., 1000 = $10.00)';
COMMENT ON COLUMN tips.message IS 'Optional message from sender to recipient';
COMMENT ON COLUMN tips.status IS 'Payment status: pending, succeeded, failed, refunded';
