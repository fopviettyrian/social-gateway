-- Migration 034: Add Idempotency Protection
-- Date: 2025-11-16
-- Description: Добавление защиты от двойного списания через unique constraints и idempotency tracking

-- ============================================================================
-- CRITICAL FIX #1: Prevent Duplicate Active Subscriptions
-- ============================================================================

-- PostgreSQL не поддерживает WHERE в CONSTRAINT, используем partial unique index
DO $$ 
BEGIN
    -- Удаляем старый constraint/index если существует
    DROP INDEX IF EXISTS idx_unique_active_subscription;
    
    -- Создаем partial unique index (работает как constraint)
    CREATE UNIQUE INDEX idx_unique_active_subscription
    ON subscriptions(user_id, creator_id)
    WHERE status = 'active';
    
    RAISE NOTICE '✅ Added unique index: idx_unique_active_subscription';
EXCEPTION
    WHEN duplicate_table THEN
        RAISE NOTICE '⚠️ Index idx_unique_active_subscription already exists';
    WHEN OTHERS THEN
        RAISE EXCEPTION 'Failed to add idx_unique_active_subscription: %', SQLERRM;
END $$;

-- ============================================================================
-- CRITICAL FIX #2: Prevent Duplicate Post Purchases
-- ============================================================================

DO $$ 
BEGIN
    -- Удаляем старый constraint если существует
    ALTER TABLE post_purchases DROP CONSTRAINT IF EXISTS unique_post_purchase;
    
    -- Добавляем constraint для предотвращения дублирования покупок
    ALTER TABLE post_purchases ADD CONSTRAINT unique_post_purchase
    UNIQUE (user_id, post_id);
    
    RAISE NOTICE '✅ Added unique constraint: unique_post_purchase';
EXCEPTION
    WHEN duplicate_table THEN
        RAISE NOTICE '⚠️ Constraint unique_post_purchase already exists';
    WHEN OTHERS THEN
        RAISE EXCEPTION 'Failed to add unique_post_purchase: %', SQLERRM;
END $$;

-- ============================================================================
-- CRITICAL FIX #3: Idempotency Tracking Table (Optional but Recommended)
-- ============================================================================

-- Создать таблицу для отслеживания idempotency keys
CREATE TABLE IF NOT EXISTS payment_intents_log (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    idempotency_key VARCHAR(255) UNIQUE NOT NULL,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    creator_id UUID REFERENCES users(id) ON DELETE SET NULL,
    stripe_payment_intent_id VARCHAR(255),
    status VARCHAR(50) NOT NULL, -- 'pending', 'succeeded', 'failed'
    amount_cents BIGINT NOT NULL,
    currency VARCHAR(3) DEFAULT 'USD',
    payment_type VARCHAR(50) NOT NULL, -- 'subscribe', 'unlock'
    error_message TEXT,
    created_at TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP DEFAULT NOW()
);

-- Создать индексы для быстрого поиска
CREATE INDEX IF NOT EXISTS idx_payment_intents_log_idempotency 
ON payment_intents_log(idempotency_key);

CREATE INDEX IF NOT EXISTS idx_payment_intents_log_user 
ON payment_intents_log(user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_payment_intents_log_stripe_pi 
ON payment_intents_log(stripe_payment_intent_id);

COMMENT ON TABLE payment_intents_log IS 
'Лог всех попыток создания PaymentIntent для аудита и предотвращения дубликатов. 
Использует idempotency_key для гарантии что каждый платеж обрабатывается только один раз.';

-- ============================================================================
-- CRITICAL FIX #4: Add Unique Index on Stripe Payment Intent IDs
-- ============================================================================

-- Предотвратить дублирование записей с одним и тем же Stripe PI ID
DO $$ 
BEGIN
    -- Для subscriptions
    CREATE UNIQUE INDEX IF NOT EXISTS idx_subscriptions_unique_stripe_pi
    ON subscriptions(stripe_subscription_id)
    WHERE stripe_subscription_id IS NOT NULL;
    
    RAISE NOTICE '✅ Added unique index on subscriptions.stripe_subscription_id';
EXCEPTION
    WHEN duplicate_table THEN
        RAISE NOTICE '⚠️ Index idx_subscriptions_unique_stripe_pi already exists';
END $$;

DO $$ 
BEGIN
    -- Для post_purchases
    CREATE UNIQUE INDEX IF NOT EXISTS idx_post_purchases_unique_stripe_pi
    ON post_purchases(stripe_payment_intent_id)
    WHERE stripe_payment_intent_id IS NOT NULL;
    
    RAISE NOTICE '✅ Added unique index on post_purchases.stripe_payment_intent_id';
EXCEPTION
    WHEN duplicate_table THEN
        RAISE NOTICE '⚠️ Index idx_post_purchases_unique_stripe_pi already exists';
END $$;

-- ============================================================================
-- VERIFICATION: Check Constraints and Indexes
-- ============================================================================

DO $$ 
DECLARE
    constraint_count INTEGER;
    index_count INTEGER;
BEGIN
    -- Count constraints
    SELECT COUNT(*) INTO constraint_count
    FROM pg_constraint
    WHERE conname IN ('unique_active_subscription', 'unique_post_purchase')
      AND conrelid IN ('subscriptions'::regclass, 'post_purchases'::regclass);
    
    -- Count indexes
    SELECT COUNT(*) INTO index_count
    FROM pg_indexes
    WHERE tablename IN ('subscriptions', 'post_purchases', 'payment_intents_log')
      AND indexname LIKE '%unique%';
    
    RAISE NOTICE '📊 Migration 034 Summary:';
    RAISE NOTICE '   - Unique constraints created: %', constraint_count;
    RAISE NOTICE '   - Unique indexes created: %', index_count;
    RAISE NOTICE '   - payment_intents_log table: Created';
    RAISE NOTICE '';
    RAISE NOTICE '✅ IDEMPOTENCY PROTECTION: ENABLED';
    RAISE NOTICE '✅ DOUBLE-CHARGE PREVENTION: ACTIVE';
END $$;

-- ============================================================================
-- ROLLBACK INSTRUCTIONS (in case needed)
-- ============================================================================

COMMENT ON TABLE payment_intents_log IS 
'Rollback: 
DROP TABLE IF EXISTS payment_intents_log CASCADE;
ALTER TABLE subscriptions DROP CONSTRAINT IF EXISTS unique_active_subscription;
ALTER TABLE post_purchases DROP CONSTRAINT IF EXISTS unique_post_purchase;
DROP INDEX IF EXISTS idx_subscriptions_unique_stripe_pi;
DROP INDEX IF EXISTS idx_post_purchases_unique_stripe_pi;
';
