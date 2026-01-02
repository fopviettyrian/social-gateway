-- Create tips table for user-to-user tips/donations
CREATE TABLE IF NOT EXISTS tips (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    sender_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    recipient_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    post_id UUID REFERENCES posts(id) ON DELETE SET NULL,
    amount_cents BIGINT NOT NULL CHECK (amount_cents > 0),
    currency VARCHAR(3) NOT NULL DEFAULT 'USD',
    status VARCHAR(20) NOT NULL DEFAULT 'pending',
    message TEXT,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

-- Create indexes for optimization
CREATE INDEX IF NOT EXISTS idx_tips_sender_id ON tips(sender_id);
CREATE INDEX IF NOT EXISTS idx_tips_recipient_id ON tips(recipient_id);
CREATE INDEX IF NOT EXISTS idx_tips_post_id ON tips(post_id);
CREATE INDEX IF NOT EXISTS idx_tips_status ON tips(status);
CREATE INDEX IF NOT EXISTS idx_tips_created_at ON tips(created_at);

-- Add constraint for status values
ALTER TABLE tips ADD CONSTRAINT tips_status_check 
    CHECK (status IN ('pending', 'succeeded', 'failed', 'refunded'));

-- Add comments for documentation
COMMENT ON TABLE tips IS 'Чаевые от пользователей к пользователям';
COMMENT ON COLUMN tips.amount_cents IS 'Сумма в центах (например, 500 = $5.00)';
COMMENT ON COLUMN tips.status IS 'Статус транзакции: pending, succeeded, failed, refunded';
COMMENT ON COLUMN tips.post_id IS 'Optional: tip для конкретного поста';
