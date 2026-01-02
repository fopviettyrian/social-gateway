-- Migration: Create search_queries table for trending searches
-- Created: 2025-11-15

-- Таблица для хранения истории поисковых запросов
CREATE TABLE IF NOT EXISTS search_queries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    query TEXT NOT NULL,
    user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    search_type VARCHAR(20) NOT NULL DEFAULT 'general', -- 'posts', 'users', 'general'
    results_count INTEGER DEFAULT 0,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

-- Индексы для оптимизации запросов
CREATE INDEX IF NOT EXISTS idx_search_queries_query ON search_queries(query);
CREATE INDEX IF NOT EXISTS idx_search_queries_created_at ON search_queries(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_search_queries_user_id ON search_queries(user_id);
CREATE INDEX IF NOT EXISTS idx_search_queries_type ON search_queries(search_type);

-- Индекс для быстрого подсчета популярных запросов
CREATE INDEX IF NOT EXISTS idx_search_queries_query_created ON search_queries(query, created_at DESC);

COMMENT ON TABLE search_queries IS 'История поисковых запросов пользователей для аналитики и trending';
COMMENT ON COLUMN search_queries.query IS 'Поисковый запрос (нормализованный)';
COMMENT ON COLUMN search_queries.search_type IS 'Тип поиска: posts, users, general';
COMMENT ON COLUMN search_queries.results_count IS 'Количество найденных результатов';
