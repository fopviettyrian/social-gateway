-- Create search_queries table for logging user search queries
CREATE TABLE IF NOT EXISTS search_queries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    query TEXT NOT NULL,
    search_type VARCHAR(50) NOT NULL,
    results_count INTEGER DEFAULT 0,
    user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

-- Create indexes for optimization
CREATE INDEX IF NOT EXISTS idx_search_queries_user_id ON search_queries(user_id);
CREATE INDEX IF NOT EXISTS idx_search_queries_query ON search_queries(query);
CREATE INDEX IF NOT EXISTS idx_search_queries_created_at ON search_queries(created_at);
CREATE INDEX IF NOT EXISTS idx_search_queries_search_type ON search_queries(search_type);

-- Add comments for documentation
COMMENT ON TABLE search_queries IS 'Логирование поисковых запросов пользователей';
COMMENT ON COLUMN search_queries.search_type IS 'Тип поиска: posts или users';
COMMENT ON COLUMN search_queries.results_count IS 'Количество результатов поиска';
