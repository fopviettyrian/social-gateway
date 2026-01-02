-- Migration: Add update_id column to media table for post updates media support
-- This allows media to be linked to either posts OR post updates

-- Add update_id column to media table
ALTER TABLE media ADD COLUMN IF NOT EXISTS update_id UUID;

-- Add index for performance
CREATE INDEX IF NOT EXISTS idx_update_media ON media(update_id);

-- Add foreign key constraint (media can belong to post updates)
ALTER TABLE media ADD CONSTRAINT fk_media_update
    FOREIGN KEY (update_id) 
    REFERENCES post_updates(id) 
    ON DELETE CASCADE;

-- Add check constraint: media can belong to a post, an update, or neither (for newly uploaded media)
-- But NOT both at the same time
ALTER TABLE media DROP CONSTRAINT IF EXISTS chk_media_parent;
ALTER TABLE media ADD CONSTRAINT chk_media_parent 
    CHECK (
        NOT (post_id IS NOT NULL AND update_id IS NOT NULL)
    );

-- Comment on the column
COMMENT ON COLUMN media.update_id IS 'Foreign key to post_updates table - allows media to be attached to timeline updates';
