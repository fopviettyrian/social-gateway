-- Migration 033: Fix Critical Paywall Issues
-- Date: 2025-11-16
-- Description: Исправление критических проблем с именами колонок и индексов

-- ============================================================================
-- FIX #1: Исправить индексы - использовать user_id вместо subscriber_id
-- ============================================================================

-- Удалить неправильные индексы из migration 032 (если они были созданы)
DROP INDEX IF EXISTS idx_subscriptions_active;
DROP INDEX IF EXISTS idx_subscriptions_expires_at;

-- Создать правильные индексы с корректными именами колонок
CREATE INDEX IF NOT EXISTS idx_subscriptions_active_fixed 
ON subscriptions(user_id, creator_id, status, current_period_end);

-- Создать индекс для cleanup запросов (expired subscriptions)
CREATE INDEX IF NOT EXISTS idx_subscriptions_expiration_check 
ON subscriptions(current_period_end, status) 
WHERE status = 'active';

-- ============================================================================
-- FIX #2: Добавить составные индексы для улучшения производительности
-- ============================================================================

-- Индекс для быстрого поиска подписок по creator (для статистики)
CREATE INDEX IF NOT EXISTS idx_subscriptions_creator_status 
ON subscriptions(creator_id, status) 
WHERE status = 'active';

-- Индекс для быстрого поиска подписок по subscriber (для профиля пользователя)
CREATE INDEX IF NOT EXISTS idx_subscriptions_user_status 
ON subscriptions(user_id, status) 
WHERE status = 'active';

-- ============================================================================
-- FIX #3: Добавить функцию для автоматического обновления expired subscriptions
-- ============================================================================

-- Функция для обновления статусов просроченных подписок
CREATE OR REPLACE FUNCTION update_expired_subscriptions()
RETURNS INTEGER AS $$
DECLARE
    updated_count INTEGER;
BEGIN
    UPDATE subscriptions
    SET status = 'expired', updated_at = CURRENT_TIMESTAMP
    WHERE status = 'active' 
      AND current_period_end < CURRENT_TIMESTAMP;
    
    GET DIAGNOSTICS updated_count = ROW_COUNT;
    RETURN updated_count;
END;
$$ LANGUAGE plpgsql;

-- Комментарий к функции
COMMENT ON FUNCTION update_expired_subscriptions() IS 
'Обновляет статусы всех активных подписок, у которых истек срок действия. 
Возвращает количество обновленных записей. 
Следует вызывать через cron job каждый час.';

-- ============================================================================
-- FIX #4: Добавить constraints для валидации данных
-- ============================================================================

-- Проверка что current_period_end в будущем (только для активных подписок)
ALTER TABLE subscriptions DROP CONSTRAINT IF EXISTS check_subscription_valid_period;
ALTER TABLE subscriptions ADD CONSTRAINT check_subscription_valid_period 
CHECK (
    status != 'active' OR current_period_end > created_at
);

-- Проверка что price_cents положительный
ALTER TABLE subscriptions DROP CONSTRAINT IF EXISTS check_subscription_positive_price;
ALTER TABLE subscriptions ADD CONSTRAINT check_subscription_positive_price 
CHECK (price_cents > 0);

-- ============================================================================
-- FIX #5: Добавить недостающие поля для payment_history
-- ============================================================================

-- Добавить subscription_id в payment_history для связи
ALTER TABLE payment_history 
ADD COLUMN IF NOT EXISTS subscription_id INTEGER REFERENCES subscriptions(id) ON DELETE SET NULL;

-- Создать индекс для быстрого поиска по subscription_id
CREATE INDEX IF NOT EXISTS idx_payment_history_subscription_id 
ON payment_history(subscription_id);

-- ============================================================================
-- FIX #6: Добавить триггер для автоматической записи в payment_history
-- ============================================================================

-- Функция для автоматической записи платежа при создании subscription
CREATE OR REPLACE FUNCTION log_subscription_payment()
RETURNS TRIGGER AS $$
BEGIN
    -- Записать платеж в payment_history только для новых подписок
    IF TG_OP = 'INSERT' AND NEW.status = 'active' THEN
        INSERT INTO payment_history (
            user_id,
            recipient_id,
            subscription_id,
            amount_cents,
            currency,
            type,
            status,
            created_at,
            processed_at
        ) VALUES (
            NEW.user_id,
            NEW.creator_id,
            NEW.id,
            NEW.price_cents,
            'USD',
            'subscription',
            'succeeded',
            NEW.created_at,
            NEW.created_at
        );
    END IF;
    
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- Создать триггер
DROP TRIGGER IF EXISTS trigger_log_subscription_payment ON subscriptions;
CREATE TRIGGER trigger_log_subscription_payment
    AFTER INSERT ON subscriptions
    FOR EACH ROW
    EXECUTE FUNCTION log_subscription_payment();

-- Комментарий к триггеру
COMMENT ON TRIGGER trigger_log_subscription_payment ON subscriptions IS 
'Автоматически создает запись в payment_history при создании новой активной подписки';

-- ============================================================================
-- FIX #7: Улучшить существующие индексы в таблице users
-- ============================================================================

-- Составной индекс для быстрой проверки private profile + discount settings
CREATE INDEX IF NOT EXISTS idx_users_paywall_settings 
ON users(is_profile_private, subscription_discount_price) 
WHERE is_profile_private = TRUE;

-- ============================================================================
-- VERIFY: Проверка правильности миграции
-- ============================================================================

-- Вывести количество индексов
DO $$ 
DECLARE
    idx_count INTEGER;
BEGIN
    SELECT COUNT(*) INTO idx_count 
    FROM pg_indexes 
    WHERE tablename = 'subscriptions' AND schemaname = 'public';
    
    RAISE NOTICE 'Total indexes on subscriptions table: %', idx_count;
END $$;

-- Вывести все индексы для проверки
SELECT 
    indexname,
    indexdef
FROM pg_indexes 
WHERE tablename = 'subscriptions' 
  AND schemaname = 'public'
ORDER BY indexname;

-- ============================================================================
-- MIGRATION COMPLETE
-- ============================================================================

COMMENT ON TABLE subscriptions IS 
'Подписки пользователей на приватные профили авторов. 
ВАЖНО: колонка user_id хранит ID подписчика (subscriber), 
creator_id хранит ID автора контента.';
