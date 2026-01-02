-- Migration 029: Create payment_methods table for storing Stripe PaymentMethod tokens
-- This table stores ONLY tokens (pm_xxx) that reference cards stored securely on Stripe
-- We NEVER store actual card numbers, CVV, or full card data

CREATE TABLE IF NOT EXISTS payment_methods (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    stripe_payment_method_id VARCHAR(255) NOT NULL UNIQUE,
    
    -- Card display information (safe to store)
    card_brand VARCHAR(20),           -- visa, mastercard, amex, etc.
    card_last4 VARCHAR(4),            -- last 4 digits for display
    card_exp_month INTEGER,           -- expiration month
    card_exp_year INTEGER,            -- expiration year
    
    -- Card metadata
    card_funding VARCHAR(20),         -- credit, debit, prepaid, unknown
    card_country VARCHAR(2),          -- ISO country code
    
    -- Default payment method flag
    is_default BOOLEAN DEFAULT false,
    
    -- Timestamps
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    
    -- Ensure each user has only one default payment method
    CONSTRAINT one_default_per_user EXCLUDE (user_id WITH =) WHERE (is_default = true)
);

-- Index for fast user lookups
CREATE INDEX IF NOT EXISTS idx_payment_methods_user_id ON payment_methods(user_id);

-- Index for Stripe PaymentMethod ID lookups
CREATE INDEX IF NOT EXISTS idx_payment_methods_stripe_pm_id ON payment_methods(stripe_payment_method_id);

-- Index for finding default payment methods
CREATE INDEX IF NOT EXISTS idx_payment_methods_default ON payment_methods(user_id, is_default) WHERE is_default = true;

-- Trigger to update updated_at timestamp
CREATE OR REPLACE FUNCTION update_payment_methods_updated_at()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = CURRENT_TIMESTAMP;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER payment_methods_updated_at
    BEFORE UPDATE ON payment_methods
    FOR EACH ROW
    EXECUTE FUNCTION update_payment_methods_updated_at();

-- Add comment for documentation
COMMENT ON TABLE payment_methods IS 'Stores Stripe PaymentMethod tokens (NOT actual card data). Cards are stored securely on Stripe servers, we only keep references (pm_xxx tokens) for charging.';
COMMENT ON COLUMN payment_methods.stripe_payment_method_id IS 'Stripe PaymentMethod ID token (e.g., pm_1ABC123xyz). References card stored on Stripe.';
COMMENT ON COLUMN payment_methods.card_last4 IS 'Last 4 digits of card for display purposes only. Safe to store per PCI guidelines.';
