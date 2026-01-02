-- Migration 049: Create search_queries table for search history and trending searches
-- Date: 2025-12-26
-- Related: SearchQuery model in search_query.go

-- Create search_queries table to track user search queries
CREATE TABLE IF NOT EXISTS search_queries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    query TEXT NOT NULL,
    raw_query TEXT,
    normalized_query TEXT,
    user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    search_type VARCHAR(20) NOT NULL DEFAULT 'general',
    results_count INTEGER DEFAULT 0,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Indexes for performance
CREATE INDEX IF NOT EXISTS idx_search_queries_user_id ON search_queries(user_id);
CREATE INDEX IF NOT EXISTS idx_search_queries_created_at ON search_queries(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_search_queries_type ON search_queries(search_type);
CREATE INDEX IF NOT EXISTS idx_search_queries_normalized ON search_queries(normalized_query);

-- Index for trending searches (most frequent queries in recent time)
CREATE INDEX IF NOT EXISTS idx_search_trending ON search_queries(created_at DESC, normalized_query);

-- Comments for documentation
COMMENT ON TABLE search_queries IS 'Tracks user search queries for history and trending searches';
COMMENT ON COLUMN search_queries.query IS 'DEPRECATED: Original query field (kept for backward compatibility)';
COMMENT ON COLUMN search_queries.raw_query IS 'The original query as entered by user';
COMMENT ON COLUMN search_queries.normalized_query IS 'Normalized query (may be mapped via aliases)';
COMMENT ON COLUMN search_queries.user_id IS 'User who performed the search (NULL for anonymous)';
COMMENT ON COLUMN search_queries.search_type IS 'Type of search (general, users, posts, crypto, etc.)';
COMMENT ON COLUMN search_queries.results_count IS 'Number of results returned';
