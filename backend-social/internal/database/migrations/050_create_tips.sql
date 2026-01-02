-- Migration 050: Create tips table for tipping functionality
-- Date: 2025-12-26
-- Related: Tip model in tip.go

-- Create tips table to track tips sent between users
CREATE TABLE IF NOT EXISTS tips (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    sender_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    recipient_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    amount_cents INTEGER NOT NULL CHECK (amount_cents > 0),
    message TEXT,
    stripe_payment_intent_id VARCHAR(255),
    stripe_charge_id VARCHAR(255),
    payment_method_id UUID REFERENCES payment_methods(id) ON DELETE SET NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'pending',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    
    -- Prevent self-tipping
    CONSTRAINT no_self_tip CHECK (sender_id != recipient_id)
);

-- Indexes for performance
CREATE INDEX IF NOT EXISTS idx_tips_sender_id ON tips(sender_id);
CREATE INDEX IF NOT EXISTS idx_tips_recipient_id ON tips(recipient_id);
CREATE INDEX IF NOT EXISTS idx_tips_created_at ON tips(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_tips_status ON tips(status);
CREATE INDEX IF NOT EXISTS idx_tips_payment_intent ON tips(stripe_payment_intent_id) WHERE stripe_payment_intent_id IS NOT NULL;

-- Comments for documentation
COMMENT ON TABLE tips IS 'Tracks tips sent between users for monetization';
COMMENT ON COLUMN tips.sender_id IS 'User who sent the tip';
COMMENT ON COLUMN tips.recipient_id IS 'User who received the tip';
COMMENT ON COLUMN tips.amount_cents IS 'Tip amount in cents';
COMMENT ON COLUMN tips.message IS 'Optional message from sender';
COMMENT ON COLUMN tips.stripe_payment_intent_id IS 'Stripe payment intent ID';
COMMENT ON COLUMN tips.stripe_charge_id IS 'Stripe charge ID';
COMMENT ON COLUMN tips.payment_method_id IS 'Payment method used';
COMMENT ON COLUMN tips.status IS 'Tip status: pending, succeeded, failed, refunded';
