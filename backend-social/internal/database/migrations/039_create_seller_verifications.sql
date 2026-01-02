-- Migration 039: Create seller_verifications table
-- Система верификации продавцов для маркетплейса

-- Таблица для хранения заявок на верификацию продавца
CREATE TABLE IF NOT EXISTS seller_verifications (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    
    -- Status верификации
    status VARCHAR(20) NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'approved', 'rejected', 'resubmitted')),
    
    -- Документы (URLs в S3 или локальное хранилище)
    passport_document_url TEXT,
    tax_id_document_url TEXT,
    bank_statement_url TEXT,
    selfie_photo_url TEXT,
    business_license_url TEXT, -- опционально для компаний
    
    -- Личная информация
    full_legal_name VARCHAR(255) NOT NULL,
    tax_id_number VARCHAR(100),
    date_of_birth DATE,
    country VARCHAR(100),
    city VARCHAR(100),
    address TEXT,
    postal_code VARCHAR(20),
    
    -- Банковская информация (для выплат)
    bank_account_info JSONB, -- {"bank_name": "", "account_number": "", "routing_number": "", "swift": ""}
    
    -- Тип продавца
    business_type VARCHAR(20) DEFAULT 'individual'
        CHECK (business_type IN ('individual', 'company')),
    company_name VARCHAR(255), -- если business_type = 'company'
    company_registration_number VARCHAR(100),
    
    -- Review admin'ом
    reviewed_by UUID REFERENCES users(id) ON DELETE SET NULL,
    reviewed_at TIMESTAMP,
    rejection_reason TEXT,
    admin_notes TEXT,
    
    -- Timestamps
    submitted_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    
    -- Constraints
    UNIQUE(user_id, status) -- Один активный статус на пользователя
);

-- Добавить поля в users table для отслеживания статуса продавца
ALTER TABLE users ADD COLUMN IF NOT EXISTS is_verified_seller BOOLEAN DEFAULT false;
ALTER TABLE users ADD COLUMN IF NOT EXISTS seller_verified_at TIMESTAMP;
ALTER TABLE users ADD COLUMN IF NOT EXISTS verification_status VARCHAR(20) DEFAULT NULL
    CHECK (verification_status IS NULL OR verification_status IN ('pending', 'approved', 'rejected'));

-- Indexes для быстрого поиска
CREATE INDEX IF NOT EXISTS idx_seller_verifications_user_id ON seller_verifications(user_id);
CREATE INDEX IF NOT EXISTS idx_seller_verifications_status ON seller_verifications(status);
CREATE INDEX IF NOT EXISTS idx_seller_verifications_submitted_at ON seller_verifications(submitted_at DESC);
CREATE INDEX IF NOT EXISTS idx_users_verified_seller ON users(is_verified_seller) WHERE is_verified_seller = true;
CREATE INDEX IF NOT EXISTS idx_users_verification_status ON users(verification_status) WHERE verification_status IS NOT NULL;

-- Trigger для автоматического обновления updated_at
CREATE OR REPLACE FUNCTION update_seller_verification_updated_at()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = CURRENT_TIMESTAMP;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER seller_verifications_updated_at
    BEFORE UPDATE ON seller_verifications
    FOR EACH ROW
    EXECUTE FUNCTION update_seller_verification_updated_at();

-- Comments для документации
COMMENT ON TABLE seller_verifications IS 'Заявки на верификацию продавцов для маркетплейса';
COMMENT ON COLUMN seller_verifications.status IS 'Статус заявки: pending, approved, rejected, resubmitted';
COMMENT ON COLUMN seller_verifications.business_type IS 'Тип продавца: individual (физлицо) или company (компания)';
COMMENT ON COLUMN seller_verifications.bank_account_info IS 'JSON с банковскими реквизитами для выплат';
COMMENT ON COLUMN users.is_verified_seller IS 'Флаг подтвержденного продавца (может продавать на маркетплейсе)';
COMMENT ON COLUMN users.verification_status IS 'Текущий статус верификации пользователя';
