-- Migration: Add is_pinned column to posts table
-- Purpose: Enable pin post feature (1 pinned post per user)
-- Date: 2025-12-16

-- Check if column exists, if not, add it
DO $$ 
BEGIN
    IF NOT EXISTS (
        SELECT 1 
        FROM information_schema.columns 
        WHERE table_name = 'posts' 
        AND column_name = 'is_pinned'
    ) THEN
        -- Add is_pinned column
        ALTER TABLE posts 
        ADD COLUMN is_pinned BOOLEAN DEFAULT FALSE;
        
        -- Add index for performance (profile queries)
        -- Index only pinned posts to save space
        CREATE INDEX idx_posts_user_pinned ON posts(user_id, is_pinned) 
        WHERE is_pinned = TRUE;
        
        RAISE NOTICE 'Column is_pinned added successfully';
    ELSE
        RAISE NOTICE 'Column is_pinned already exists';
    END IF;
END $$;

-- Verify the column was added
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 
        FROM information_schema.columns 
        WHERE table_name = 'posts' 
        AND column_name = 'is_pinned'
    ) THEN
        RAISE NOTICE '✅ Migration completed: is_pinned column exists';
    ELSE
        RAISE EXCEPTION '❌ Migration failed: is_pinned column not found';
    END IF;
END $$;
