-- Migration 051: Create crypto_keyword_aliases table
-- Purpose: Store crypto keyword aliases for normalizing search queries

CREATE TABLE IF NOT EXISTS crypto_keyword_aliases (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    canonical TEXT NOT NULL,
    alias TEXT NOT NULL,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT unique_canonical_alias UNIQUE(canonical, alias)
);

-- Create indexes for fast lookups
CREATE INDEX IF NOT EXISTS idx_crypto_aliases_alias ON crypto_keyword_aliases(alias);
CREATE INDEX IF NOT EXISTS idx_crypto_aliases_canonical ON crypto_keyword_aliases(canonical);

-- Add comment
COMMENT ON TABLE crypto_keyword_aliases IS 'Maps crypto keyword aliases to canonical forms (e.g., bitcoin -> btc)';
COMMENT ON COLUMN crypto_keyword_aliases.canonical IS 'The canonical/standard form of the keyword (e.g., btc, eth)';
COMMENT ON COLUMN crypto_keyword_aliases.alias IS 'An alias that maps to the canonical form (e.g., bitcoin, ethereum)';
