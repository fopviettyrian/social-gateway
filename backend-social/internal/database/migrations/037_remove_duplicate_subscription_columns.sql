-- Remove duplicate columns from subscriptions table
-- Keep: user_id, creator_id
-- Remove: subscriber_id, author_id (duplicates from old migrations)

-- Step 1: Drop foreign key constraints for duplicate columns
ALTER TABLE subscriptions 
DROP CONSTRAINT IF EXISTS fk_subscriptions_subscriber;

ALTER TABLE subscriptions 
DROP CONSTRAINT IF EXISTS fk_subscriptions_author;

-- Step 2: Drop indexes for duplicate columns
DROP INDEX IF EXISTS idx_subscriber;
DROP INDEX IF EXISTS idx_author;
DROP INDEX IF EXISTS idx_subscription_unique;
DROP INDEX IF EXISTS idx_subscriptions_active;
DROP INDEX IF EXISTS idx_subscriptions_subscriber_id;

-- Step 3: Drop duplicate columns
ALTER TABLE subscriptions 
DROP COLUMN IF EXISTS subscriber_id;

ALTER TABLE subscriptions 
DROP COLUMN IF EXISTS author_id;

-- Step 4: Drop old migration columns if they exist
ALTER TABLE subscriptions
DROP COLUMN IF EXISTS started_at;

ALTER TABLE subscriptions
DROP COLUMN IF EXISTS expires_at;

ALTER TABLE subscriptions
DROP COLUMN IF EXISTS created_via;

COMMENT ON TABLE subscriptions IS 'Cleaned: Removed duplicate columns subscriber_id, author_id. Using user_id, creator_id only.';
