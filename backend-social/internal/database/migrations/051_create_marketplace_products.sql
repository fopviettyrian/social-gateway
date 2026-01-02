-- Migration: Create marketplace_products table
-- Description: Core table for all marketplace products (courses, bots, consultants, etc.)

-- Main products table
CREATE TABLE IF NOT EXISTS marketplace_products (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    
    -- Seller information
    seller_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    
    -- Basic product info
    name VARCHAR(255) NOT NULL,
    slug VARCHAR(300) UNIQUE, -- URL-friendly name
    description TEXT,
    short_description TEXT,
    
    -- Pricing (stored in cents for precision)
    price BIGINT NOT NULL CHECK (price >= 0), -- in cents (e.g., 9900 = $99.00)
    compare_at_price BIGINT, -- Original price for showing discounts
    discount_percentage INTEGER DEFAULT 0 CHECK (discount_percentage >= 0 AND discount_percentage <= 100),
    
    -- Media
    images TEXT[] DEFAULT '{}', -- Array of image URLs
    thumbnail_url TEXT, -- Main thumbnail
    
    -- Categorization
    category VARCHAR(50) NOT NULL CHECK (category IN (
        'course',      -- Educational courses
        'bot',         -- Trading bots/algorithms
        'consultant',  -- Consulting services
        'signal',      -- Trading signals
        'indicator',   -- Technical indicators
        'strategy'     -- Trading strategies
    )),
    type VARCHAR(20) NOT NULL DEFAULT 'digital' CHECK (type IN ('digital', 'physical')),
    tags TEXT[] DEFAULT '{}', -- Array of tags for filtering
    
    -- Inventory
    stock INTEGER NOT NULL DEFAULT 0 CHECK (stock >= 0),
    unlimited_stock BOOLEAN NOT NULL DEFAULT true,
    
    -- Engagement metrics
    views_count INTEGER NOT NULL DEFAULT 0,
    sales_count INTEGER NOT NULL DEFAULT 0,
    rating DECIMAL(3,2) DEFAULT 0.0 CHECK (rating >= 0 AND rating <= 5),
    reviews_count INTEGER NOT NULL DEFAULT 0,
    favorites_count INTEGER NOT NULL DEFAULT 0,
    
    -- Status
    status VARCHAR(20) NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'active', 'archived', 'deleted')),
    
    -- Product-specific metadata (stored as JSONB for flexibility)
    -- For courses: { curriculum, videos, instructor_name, duration, level, lectures, assets, etc. }
    -- For bots: { performance_metrics, supported_exchanges, features, etc. }
    -- For consultants: { availability, specialization, experience, etc. }
    metadata JSONB DEFAULT '{}',
    
    -- SEO
    meta_title VARCHAR(255),
    meta_description TEXT,
    meta_keywords TEXT[] DEFAULT '{}',
    
    -- Timestamps
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    published_at TIMESTAMP WITH TIME ZONE,
    deleted_at TIMESTAMP WITH TIME ZONE
);

-- Product reviews table
CREATE TABLE IF NOT EXISTS marketplace_product_reviews (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id UUID NOT NULL REFERENCES marketplace_products(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    
    rating INTEGER NOT NULL CHECK (rating >= 1 AND rating <= 5),
    title VARCHAR(255),
    comment TEXT,
    
    -- Helpful votes
    helpful_count INTEGER NOT NULL DEFAULT 0,
    
    -- Status
    status VARCHAR(20) NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'hidden')),
    
    -- Timestamps
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    
    -- Prevent multiple reviews from same user
    UNIQUE(product_id, user_id)
);

-- Product views tracking (for analytics)
CREATE TABLE IF NOT EXISTS marketplace_product_views (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    product_id UUID NOT NULL REFERENCES marketplace_products(id) ON DELETE CASCADE,
    user_id UUID REFERENCES users(id) ON DELETE SET NULL, -- Can be null for anonymous views
    
    -- View metadata
    ip_address INET,
    user_agent TEXT,
    referrer TEXT,
    
    viewed_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

-- Indexes for performance
CREATE INDEX IF NOT EXISTS idx_marketplace_products_seller_id ON marketplace_products(seller_id);
CREATE INDEX IF NOT EXISTS idx_marketplace_products_category ON marketplace_products(category);
CREATE INDEX IF NOT EXISTS idx_marketplace_products_status ON marketplace_products(status);
CREATE INDEX IF NOT EXISTS idx_marketplace_products_slug ON marketplace_products(slug);
CREATE INDEX IF NOT EXISTS idx_marketplace_products_created_at ON marketplace_products(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_marketplace_products_rating ON marketplace_products(rating DESC);
CREATE INDEX IF NOT EXISTS idx_marketplace_products_sales_count ON marketplace_products(sales_count DESC);
CREATE INDEX IF NOT EXISTS idx_marketplace_products_price ON marketplace_products(price);

-- JSONB indexes for metadata queries
CREATE INDEX IF NOT EXISTS idx_marketplace_products_metadata_gin ON marketplace_products USING GIN (metadata);

-- Review indexes
CREATE INDEX IF NOT EXISTS idx_marketplace_product_reviews_product_id ON marketplace_product_reviews(product_id);
CREATE INDEX IF NOT EXISTS idx_marketplace_product_reviews_user_id ON marketplace_product_reviews(user_id);
CREATE INDEX IF NOT EXISTS idx_marketplace_product_reviews_rating ON marketplace_product_reviews(rating);
CREATE INDEX IF NOT EXISTS idx_marketplace_product_reviews_status ON marketplace_product_reviews(status);

-- View indexes
CREATE INDEX IF NOT EXISTS idx_marketplace_product_views_product_id ON marketplace_product_views(product_id);
CREATE INDEX IF NOT EXISTS idx_marketplace_product_views_user_id ON marketplace_product_views(user_id);
CREATE INDEX IF NOT EXISTS idx_marketplace_product_views_viewed_at ON marketplace_product_views(viewed_at DESC);

-- Function to update updated_at timestamp
CREATE OR REPLACE FUNCTION update_marketplace_products_updated_at()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = CURRENT_TIMESTAMP;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- Trigger to auto-update updated_at
CREATE TRIGGER marketplace_products_updated_at
    BEFORE UPDATE ON marketplace_products
    FOR EACH ROW
    EXECUTE FUNCTION update_marketplace_products_updated_at();

-- Function to generate slug from name
CREATE OR REPLACE FUNCTION generate_product_slug(product_name TEXT)
RETURNS TEXT AS $$
DECLARE
    base_slug TEXT;
    final_slug TEXT;
    counter INTEGER := 0;
BEGIN
    -- Convert to lowercase, replace spaces and special chars with hyphens
    base_slug := lower(regexp_replace(product_name, '[^a-zA-Z0-9]+', '-', 'g'));
    
    -- Remove leading/trailing hyphens
    base_slug := trim(both '-' from base_slug);
    
    final_slug := base_slug;
    
    -- Check if slug exists and add counter if needed
    WHILE EXISTS (SELECT 1 FROM marketplace_products WHERE slug = final_slug) LOOP
        counter := counter + 1;
        final_slug := base_slug || '-' || counter;
    END LOOP;
    
    RETURN final_slug;
END;
$$ LANGUAGE plpgsql;

-- Function to update product rating from reviews
CREATE OR REPLACE FUNCTION update_product_rating()
RETURNS TRIGGER AS $$
DECLARE
    avg_rating DECIMAL(3,2);
    review_count INTEGER;
BEGIN
    -- Calculate average rating and count for the product
    SELECT 
        COALESCE(AVG(rating)::DECIMAL(3,2), 0.0),
        COUNT(*)
    INTO avg_rating, review_count
    FROM marketplace_product_reviews
    WHERE product_id = COALESCE(NEW.product_id, OLD.product_id)
    AND status = 'approved';
    
    -- Update product with new rating and count
    UPDATE marketplace_products
    SET 
        rating = avg_rating,
        reviews_count = review_count
    WHERE id = COALESCE(NEW.product_id, OLD.product_id);
    
    RETURN COALESCE(NEW, OLD);
END;
$$ LANGUAGE plpgsql;

-- Trigger to auto-update product rating when review is added/updated/deleted
CREATE TRIGGER update_product_rating_on_review
    AFTER INSERT OR UPDATE OR DELETE ON marketplace_product_reviews
    FOR EACH ROW
    EXECUTE FUNCTION update_product_rating();

-- Function to increment views count
CREATE OR REPLACE FUNCTION increment_product_views()
RETURNS TRIGGER AS $$
BEGIN
    UPDATE marketplace_products
    SET views_count = views_count + 1
    WHERE id = NEW.product_id;
    
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- Trigger to auto-increment views
CREATE TRIGGER increment_product_views_on_view
    AFTER INSERT ON marketplace_product_views
    FOR EACH ROW
    EXECUTE FUNCTION increment_product_views();

-- Comments for documentation
COMMENT ON TABLE marketplace_products IS 'Core marketplace products table supporting courses, bots, consultants, and more';
COMMENT ON TABLE marketplace_product_reviews IS 'User reviews and ratings for marketplace products';
COMMENT ON TABLE marketplace_product_views IS 'Product view tracking for analytics';

COMMENT ON COLUMN marketplace_products.price IS 'Product price in cents (e.g., 9900 = $99.00)';
COMMENT ON COLUMN marketplace_products.compare_at_price IS 'Original price for showing discounts (optional)';
COMMENT ON COLUMN marketplace_products.metadata IS 'JSONB field for category-specific data: curriculum for courses, performance for bots, etc.';
COMMENT ON COLUMN marketplace_products.slug IS 'URL-friendly product identifier (auto-generated from name)';

-- Example metadata structures:
-- COURSE: { "curriculum": [...], "videos": [...], "instructor_name": "...", "duration": "12 weeks", "level": "Advanced", "lectures": "48 lessons", "assets": ["Crypto", "Stocks"] }
-- BOT: { "performance": {...}, "supported_exchanges": ["Binance", "Coinbase"], "strategy_type": "...", "backtested_results": {...} }
-- CONSULTANT: { "availability": "...", "specialization": [...], "experience_years": 5, "hourly_rate": 15000, "languages": ["en", "ru"] }
