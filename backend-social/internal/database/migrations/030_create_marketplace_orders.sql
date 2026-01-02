-- Migration: Create marketplace orders tables
-- Description: Tables for marketplace order management with Stripe integration

-- Orders table
CREATE TABLE IF NOT EXISTS marketplace_orders (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    order_number VARCHAR(50) NOT NULL UNIQUE, -- e.g., ORD-2024-001234
    
    -- Pricing (stored in cents for precision)
    subtotal BIGINT NOT NULL, -- Sum of all items
    shipping_cost BIGINT NOT NULL,
    tax BIGINT NOT NULL,
    total BIGINT NOT NULL, -- subtotal + shipping + tax
    
    -- Shipping address (stored as JSONB)
    shipping_address JSONB NOT NULL,
    
    -- Shipping method (stored as JSONB with id, name, price, estimatedDays)
    shipping_method JSONB NOT NULL,
    tracking_number VARCHAR(100),
    
    -- Status
    order_status VARCHAR(20) NOT NULL DEFAULT 'pending' 
        CHECK (order_status IN ('pending', 'processing', 'shipped', 'delivered', 'cancelled', 'refunded')),
    payment_status VARCHAR(20) NOT NULL DEFAULT 'pending'
        CHECK (payment_status IN ('pending', 'paid', 'failed', 'refunded')),
    
    -- Stripe integration
    stripe_payment_intent_id VARCHAR(255),
    stripe_charge_id VARCHAR(255),
    
    -- Notes
    customer_notes TEXT,
    admin_notes TEXT,
    
    -- Timestamps
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    paid_at TIMESTAMP WITH TIME ZONE,
    shipped_at TIMESTAMP WITH TIME ZONE,
    delivered_at TIMESTAMP WITH TIME ZONE,
    cancelled_at TIMESTAMP WITH TIME ZONE
);

-- Order items table
CREATE TABLE IF NOT EXISTS marketplace_order_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id UUID NOT NULL REFERENCES marketplace_orders(id) ON DELETE CASCADE,
    
    -- Product info (snapshot at time of purchase)
    product_id VARCHAR(50) NOT NULL, -- Reference to mock product data
    product_name VARCHAR(255) NOT NULL,
    product_image TEXT NOT NULL,
    
    -- Purchase details
    quantity INTEGER NOT NULL CHECK (quantity > 0),
    price BIGINT NOT NULL, -- Price per unit in cents at time of purchase
    subtotal BIGINT NOT NULL, -- price * quantity
    
    -- Selected options (optional)
    selected_color VARCHAR(100),
    selected_size VARCHAR(50),
    
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

-- Indexes for performance
CREATE INDEX IF NOT EXISTS idx_marketplace_orders_user_id ON marketplace_orders(user_id);
CREATE INDEX IF NOT EXISTS idx_marketplace_orders_order_number ON marketplace_orders(order_number);
CREATE INDEX IF NOT EXISTS idx_marketplace_orders_order_status ON marketplace_orders(order_status);
CREATE INDEX IF NOT EXISTS idx_marketplace_orders_payment_status ON marketplace_orders(payment_status);
CREATE INDEX IF NOT EXISTS idx_marketplace_orders_created_at ON marketplace_orders(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_marketplace_orders_stripe_payment_intent ON marketplace_orders(stripe_payment_intent_id);

CREATE INDEX IF NOT EXISTS idx_marketplace_order_items_order_id ON marketplace_order_items(order_id);
CREATE INDEX IF NOT EXISTS idx_marketplace_order_items_product_id ON marketplace_order_items(product_id);

-- Function to update updated_at timestamp
CREATE OR REPLACE FUNCTION update_marketplace_orders_updated_at()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = CURRENT_TIMESTAMP;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- Trigger to auto-update updated_at
CREATE TRIGGER marketplace_orders_updated_at
    BEFORE UPDATE ON marketplace_orders
    FOR EACH ROW
    EXECUTE FUNCTION update_marketplace_orders_updated_at();

-- Function to generate order number
CREATE OR REPLACE FUNCTION generate_marketplace_order_number()
RETURNS VARCHAR(50) AS $$
DECLARE
    new_number VARCHAR(50);
    year_part VARCHAR(4);
    sequence_part VARCHAR(6);
BEGIN
    year_part := TO_CHAR(CURRENT_DATE, 'YYYY');
    
    -- Get next sequence number for this year
    SELECT LPAD((COUNT(*) + 1)::TEXT, 6, '0')
    INTO sequence_part
    FROM marketplace_orders
    WHERE order_number LIKE 'ORD-' || year_part || '-%';
    
    new_number := 'ORD-' || year_part || '-' || sequence_part;
    
    RETURN new_number;
END;
$$ LANGUAGE plpgsql;

-- Comments for documentation
COMMENT ON TABLE marketplace_orders IS 'Marketplace orders with Stripe payment integration';
COMMENT ON TABLE marketplace_order_items IS 'Individual items in marketplace orders';

COMMENT ON COLUMN marketplace_orders.subtotal IS 'Sum of all item prices in cents';
COMMENT ON COLUMN marketplace_orders.shipping_cost IS 'Shipping cost in cents';
COMMENT ON COLUMN marketplace_orders.tax IS 'Tax amount in cents (typically 10%)';
COMMENT ON COLUMN marketplace_orders.total IS 'Total order amount in cents (subtotal + shipping + tax)';

COMMENT ON COLUMN marketplace_orders.shipping_address IS 'JSONB: {firstName, lastName, email, phone, address, apartment, city, state, zipCode, country}';
COMMENT ON COLUMN marketplace_orders.shipping_method IS 'JSONB: {id, name, price, estimatedDays, description}';

COMMENT ON COLUMN marketplace_orders.order_status IS 'Order fulfillment status: pending, processing, shipped, delivered, cancelled, refunded';
COMMENT ON COLUMN marketplace_orders.payment_status IS 'Payment processing status: pending, paid, failed, refunded';

COMMENT ON COLUMN marketplace_order_items.price IS 'Price per unit in cents at time of purchase (snapshot)';
COMMENT ON COLUMN marketplace_order_items.subtotal IS 'Line item total: price * quantity in cents';
