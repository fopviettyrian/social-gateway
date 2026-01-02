-- Drop constraint first
ALTER TABLE tips DROP CONSTRAINT IF EXISTS tips_status_check;

-- Drop indexes
DROP INDEX IF EXISTS idx_tips_created_at;
DROP INDEX IF EXISTS idx_tips_status;
DROP INDEX IF EXISTS idx_tips_post_id;
DROP INDEX IF EXISTS idx_tips_recipient_id;
DROP INDEX IF EXISTS idx_tips_sender_id;

-- Drop table
DROP TABLE IF EXISTS tips;
