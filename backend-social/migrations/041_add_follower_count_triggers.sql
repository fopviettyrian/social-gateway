-- ================================================================
-- Migration 041: Add Triggers for Auto-Syncing Follower Counts
-- ================================================================
-- This migration adds PostgreSQL triggers to automatically update
-- users.followers_count and users.following_count when records
-- are inserted or deleted from the follows table.
--
-- This ensures counts are ALWAYS in sync, even when:
-- - Direct SQL operations are performed
-- - Bulk operations occur
-- - Manual database maintenance is done
--
-- Created: 2025-12-21
-- ================================================================

-- ================================================================
-- STEP 1: Create Trigger Function
-- ================================================================
-- This function is called automatically after INSERT/DELETE on follows table

CREATE OR REPLACE FUNCTION sync_follower_counts()
RETURNS TRIGGER AS $$
BEGIN
    -- Handle INSERT operation
    IF TG_OP = 'INSERT' THEN
        -- Increment following_count for the follower
        UPDATE users 
        SET following_count = following_count + 1 
        WHERE id = NEW.follower_id;
        
        -- Increment followers_count for the followed user
        UPDATE users 
        SET followers_count = followers_count + 1 
        WHERE id = NEW.following_id;
        
        -- Log the operation (optional, for debugging)
        RAISE NOTICE 'Follow created: % -> %, counts incremented', NEW.follower_id, NEW.following_id;
        
        RETURN NEW;
    
    -- Handle DELETE operation
    ELSIF TG_OP = 'DELETE' THEN
        -- Decrement following_count for the follower
        UPDATE users 
        SET following_count = GREATEST(following_count - 1, 0)
        WHERE id = OLD.follower_id;
        
        -- Decrement followers_count for the followed user
        UPDATE users 
        SET followers_count = GREATEST(followers_count - 1, 0)
        WHERE id = OLD.following_id;
        
        -- Log the operation (optional, for debugging)
        RAISE NOTICE 'Follow deleted: % -> %, counts decremented', OLD.follower_id, OLD.following_id;
        
        RETURN OLD;
    END IF;
    
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;


-- ================================================================
-- STEP 2: Create Trigger
-- ================================================================
-- This trigger fires AFTER each INSERT or DELETE on the follows table

DROP TRIGGER IF EXISTS follower_counts_sync_trigger ON follows;

CREATE TRIGGER follower_counts_sync_trigger
AFTER INSERT OR DELETE ON follows
FOR EACH ROW
EXECUTE FUNCTION sync_follower_counts();


-- ================================================================
-- STEP 3: Add Comments for Documentation
-- ================================================================

COMMENT ON FUNCTION sync_follower_counts() IS 
'Automatically updates users.followers_count and users.following_count when follows records are inserted or deleted. Uses GREATEST() to prevent negative counts.';

COMMENT ON TRIGGER follower_counts_sync_trigger ON follows IS 
'Auto-syncs follower counts in users table whenever follows table is modified';


-- ================================================================
-- STEP 4: Sync Existing Data (Important!)
-- ================================================================
-- Recalculate all counts to match actual data in follows table
-- This ensures we start with correct baseline

-- Update followers_count for all users
UPDATE users u
SET followers_count = (
    SELECT COUNT(*) 
    FROM follows f 
    WHERE f.following_id = u.id
);

-- Update following_count for all users
UPDATE users u
SET following_count = (
    SELECT COUNT(*) 
    FROM follows f 
    WHERE f.follower_id = u.id
);


-- ================================================================
-- VERIFICATION QUERY
-- ================================================================
-- Run this to verify triggers are installed correctly

DO $$
DECLARE
    trigger_exists BOOLEAN;
    function_exists BOOLEAN;
BEGIN
    -- Check if trigger exists
    SELECT EXISTS (
        SELECT 1 
        FROM pg_trigger 
        WHERE tgname = 'follower_counts_sync_trigger'
    ) INTO trigger_exists;
    
    -- Check if function exists
    SELECT EXISTS (
        SELECT 1 
        FROM pg_proc 
        WHERE proname = 'sync_follower_counts'
    ) INTO function_exists;
    
    -- Report status
    IF trigger_exists AND function_exists THEN
        RAISE NOTICE '✅ Trigger and function installed successfully';
    ELSE
        RAISE WARNING '❌ Installation incomplete - trigger_exists: %, function_exists: %', trigger_exists, function_exists;
    END IF;
END $$;


-- ================================================================
-- ROLLBACK (if needed)
-- ================================================================
-- Uncomment and run these commands to remove the trigger

-- DROP TRIGGER IF EXISTS follower_counts_sync_trigger ON follows;
-- DROP FUNCTION IF EXISTS sync_follower_counts();
