-- Migration 052: Update search_queries table for query normalization
-- Purpose: Add raw_query and normalized_query columns to support alias mapping

-- Add new columns
ALTER TABLE search_queries 
    ADD COLUMN IF NOT EXISTS raw_query TEXT,
    ADD COLUMN IF NOT EXISTS normalized_query TEXT;

-- Migrate existing data: copy 'query' to both raw_query and normalized_query
UPDATE search_queries 
SET raw_query = query, 
    normalized_query = LOWER(TRIM(query))
WHERE raw_query IS NULL OR normalized_query IS NULL;

-- Create indexes for better performance
CREATE INDEX IF NOT EXISTS idx_search_queries_normalized ON search_queries(normalized_query);
CREATE INDEX IF NOT EXISTS idx_search_queries_user_normalized_time ON search_queries(user_id, normalized_query, created_at);

-- Add comments
COMMENT ON COLUMN search_queries.raw_query IS 'The original query as entered by the user';
COMMENT ON COLUMN search_queries.normalized_query IS 'The normalized query used for aggregation (may be mapped via crypto_keyword_aliases)';
