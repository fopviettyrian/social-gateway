-- Migration 041: Add device notice token fields for login banner
-- Purpose: Store device-specific token to show "restore account" banner on login page
-- Security: Token is hashed (SHA-256), expires with deletion_scheduled_at
-- Created: 2025-12-19

-- Add device notice token fields (idempotent - safe to run multiple times)
DO $$ 
BEGIN
    -- Add device_notice_token_hash column
    IF NOT EXISTS (
        SELECT 1 FROM information_schema.columns 
        WHERE table_name='users' AND column_name='device_notice_token_hash'
    ) THEN
        ALTER TABLE users ADD COLUMN device_notice_token_hash VARCHAR(255);
        RAISE NOTICE 'Added column: device_notice_token_hash';
    ELSE
        RAISE NOTICE 'Column already exists: device_notice_token_hash';
    END IF;
    
    -- Add device_notice_expires_at column
    IF NOT EXISTS (
        SELECT 1 FROM information_schema.columns 
        WHERE table_name='users' AND column_name='device_notice_expires_at'
    ) THEN
        ALTER TABLE users ADD COLUMN device_notice_expires_at TIMESTAMP;
        RAISE NOTICE 'Added column: device_notice_expires_at';
    ELSE
        RAISE NOTICE 'Column already exists: device_notice_expires_at';
    END IF;
    
    -- Add device_notice_created_at column
    IF NOT EXISTS (
        SELECT 1 FROM information_schema.columns 
        WHERE table_name='users' AND column_name='device_notice_created_at'
    ) THEN
        ALTER TABLE users ADD COLUMN device_notice_created_at TIMESTAMP;
        RAISE NOTICE 'Added column: device_notice_created_at';
    ELSE
        RAISE NOTICE 'Column already exists: device_notice_created_at';
    END IF;
    
    RAISE NOTICE '✅ Migration 041 completed successfully';
END $$;

-- Create index for faster token lookup (optional but recommended)
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_indexes 
        WHERE tablename='users' AND indexname='idx_users_device_notice_token_hash'
    ) THEN
        CREATE INDEX idx_users_device_notice_token_hash ON users(device_notice_token_hash);
        RAISE NOTICE 'Created index: idx_users_device_notice_token_hash';
    ELSE
        RAISE NOTICE 'Index already exists: idx_users_device_notice_token_hash';
    END IF;
END $$;
