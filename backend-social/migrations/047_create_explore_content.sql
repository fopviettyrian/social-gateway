-- Migration: Create explore content tables
-- Created: 2025-12-15
-- Purpose: Add tables for explore collections and stories

-- ============================================
-- EXPLORE COLLECTIONS
-- ============================================
CREATE TABLE IF NOT EXISTS explore_collections (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    title VARCHAR(255) NOT NULL,
    description TEXT NOT NULL,
    accent VARCHAR(100) NOT NULL, -- CSS gradient classes
    topics TEXT[] NOT NULL, -- Array of topic tags
    display_order INTEGER DEFAULT 0,
    is_active BOOLEAN DEFAULT true,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

-- ============================================
-- EXPLORE STORIES
-- ============================================
CREATE TABLE IF NOT EXISTS explore_stories (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    category VARCHAR(100) NOT NULL,
    title VARCHAR(500) NOT NULL,
    summary TEXT NOT NULL,
    author VARCHAR(255) NOT NULL, -- Author handle like @macroclub
    read_time VARCHAR(50) NOT NULL, -- e.g., "6 phút"
    tags TEXT[] NOT NULL, -- Array of tags
    display_order INTEGER DEFAULT 0,
    is_active BOOLEAN DEFAULT true,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

-- ============================================
-- INDEXES
-- ============================================
CREATE INDEX IF NOT EXISTS idx_explore_collections_active ON explore_collections(is_active, display_order);
CREATE INDEX IF NOT EXISTS idx_explore_collections_topics ON explore_collections USING GIN(topics);
CREATE INDEX IF NOT EXISTS idx_explore_stories_active ON explore_stories(is_active, display_order);
CREATE INDEX IF NOT EXISTS idx_explore_stories_tags ON explore_stories USING GIN(tags);
CREATE INDEX IF NOT EXISTS idx_explore_stories_category ON explore_stories(category);

-- ============================================
-- SEED DATA (Vietnamese)
-- ============================================
INSERT INTO explore_collections (title, description, accent, topics, display_order) VALUES
('Chiến lược vĩ mô 2025', '14 bộ sưu tập phân tích kinh tế vĩ mô và tiền tệ', 'from-[#A06AFF] to-[#482090]', ARRAY['Thị trường', 'Tin tức thế giới', 'Hợp đồng tương lai'], 1),
('AI Alpha Insider', 'Giao dịch tốt nhất ở giao điểm công nghệ và thị trường', 'from-[#4FC3F7] to-[#8057FF]', ARRAY['AI', 'Thị trường'], 2),
('Trader chuyên nghiệp', 'Tín hiệu, phiên trực tiếp và phòng cố vấn', 'from-[#2EBD85] to-[#0F6D40]', ARRAY['Thị trường', 'Hợp đồng tương lai'], 3),
('Cuối tuần cùng Trader', 'Phân tích biểu đồ và toán học quyền chọn hàng đầu', 'from-[#FF8A65] to-[#C96BFF]', ARRAY['Tiền mã hóa', 'NFT', 'Hợp đồng tương lai'], 4);

INSERT INTO explore_stories (category, title, summary, author, read_time, tags, display_order) VALUES
('Xu hướng', 'Quỹ bảo hiểm rủi ro qua quyền chọn vàng — điều này có nghĩa gì', 'Quyền chọn vàng lại trở thành tâm điểm: các quỹ bảo vệ danh mục đầu tư khỏi biến động lợi suất. Phân tích các mức quan trọng, kịch bản và tác động đến tiền tệ.', '@macroclub', '6 phút', ARRAY['Thị trường', 'Tin tức thế giới', 'Hợp đồng tương lai'], 1),
('AI', 'Cách áp dụng chỉ báo GPT trong giao dịch ngày mà không quá khớp', 'Đội ngũ AI Alpha chia sẻ quy trình hoàn chỉnh: từ làm sạch dữ liệu đến chiến lược thoát. Cộng thêm - danh sách các gợi ý đã kiểm chứng.', '@quantum', '8 phút', ARRAY['AI', 'Thị trường'], 2),
('Crypto', 'Token cơ sở hạ tầng: ai sẽ sống sót sau halving', 'Các dự án giải quyết vấn đề L2 và truyền dữ liệu đang hoạt động tốt hơn thị trường. Ba ý tưởng có tương quan thấp với BTC.', '@chainpulse', '5 phút', ARRAY['Tiền mã hóa', 'NFT'], 3),
('Thị trường', 'Radar IPO: các công ty nào sắp ra mắt trong những tháng tới', 'Top 7 đợt niêm yết hàng đầu với đánh giá hệ số, nhu cầu và các giai đoạn khóa sắp tới.', '@dealflow', '7 phút', ARRAY['IPO', 'Thị trường'], 4);
