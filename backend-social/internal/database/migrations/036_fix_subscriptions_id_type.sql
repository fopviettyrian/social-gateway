-- Fix subscriptions table ID type mismatch
-- The Go model expects UUID but database has INTEGER

-- Step 1: Drop foreign keys that reference subscriptions.id
ALTER TABLE IF EXISTS payment_history 
DROP CONSTRAINT IF EXISTS payment_history_subscription_id_fkey;

-- Step 2: Drop the existing sequence
DROP SEQUENCE IF EXISTS subscriptions_id_seq CASCADE;

-- Step 3: Change id column type to UUID with gen_random_uuid() default
ALTER TABLE subscriptions 
DROP CONSTRAINT IF EXISTS subscriptions_pkey CASCADE;

ALTER TABLE subscriptions 
ALTER COLUMN id DROP DEFAULT,
ALTER COLUMN id TYPE UUID USING gen_random_uuid();

ALTER TABLE subscriptions 
ALTER COLUMN id SET DEFAULT gen_random_uuid();

-- Step 4: Re-add primary key constraint
ALTER TABLE subscriptions 
ADD PRIMARY KEY (id);

-- Step 5: Make current_period_end NOT NULL (as per Go model)
UPDATE subscriptions SET current_period_end = CURRENT_TIMESTAMP WHERE current_period_end IS NULL;
ALTER TABLE subscriptions 
ALTER COLUMN current_period_end SET NOT NULL;

-- Step 6: Change payment_history.subscription_id to UUID as well
ALTER TABLE IF EXISTS payment_history 
ALTER COLUMN subscription_id TYPE UUID USING NULL;

-- Step 7: Re-add foreign key
ALTER TABLE IF EXISTS payment_history 
ADD CONSTRAINT payment_history_subscription_id_fkey 
FOREIGN KEY (subscription_id) REFERENCES subscriptions(id) ON DELETE SET NULL;

-- Step 8: Also fix post_purchases.id to UUID
ALTER TABLE post_purchases 
DROP CONSTRAINT IF EXISTS post_purchases_pkey CASCADE;

DROP SEQUENCE IF EXISTS post_purchases_id_seq CASCADE;

ALTER TABLE post_purchases 
ALTER COLUMN id DROP DEFAULT,
ALTER COLUMN id TYPE UUID USING gen_random_uuid();

ALTER TABLE post_purchases 
ALTER COLUMN id SET DEFAULT gen_random_uuid();

ALTER TABLE post_purchases 
ADD PRIMARY KEY (id);

-- Step 9: Also fix payment_history.id to UUID
ALTER TABLE payment_history 
DROP CONSTRAINT IF EXISTS payment_history_pkey CASCADE;

DROP SEQUENCE IF EXISTS payment_history_id_seq CASCADE;

ALTER TABLE payment_history 
ALTER COLUMN id DROP DEFAULT,
ALTER COLUMN id TYPE UUID USING gen_random_uuid();

ALTER TABLE payment_history 
ALTER COLUMN id SET DEFAULT gen_random_uuid();

ALTER TABLE payment_history 
ADD PRIMARY KEY (id);

COMMENT ON TABLE subscriptions IS 'Fixed: ID changed from INTEGER to UUID to match Go model';
