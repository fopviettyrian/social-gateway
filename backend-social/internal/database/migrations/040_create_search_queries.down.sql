-- Drop indexes first
DROP INDEX IF EXISTS idx_search_queries_search_type;
DROP INDEX IF EXISTS idx_search_queries_created_at;
DROP INDEX IF EXISTS idx_search_queries_query;
DROP INDEX IF EXISTS idx_search_queries_user_id;

-- Drop table
DROP TABLE IF EXISTS search_queries;
