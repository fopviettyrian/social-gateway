package models

import (
	"time"

	"github.com/google/uuid"
)

// CryptoKeywordAlias represents a mapping between crypto keyword aliases and their canonical forms
type CryptoKeywordAlias struct {
	ID        uuid.UUID `gorm:"type:uuid;primary_key;default:gen_random_uuid()" json:"id"`
	Canonical string    `gorm:"type:text;not null" json:"canonical"` // Canonical form (e.g., "btc")
	Alias     string    `gorm:"type:text;not null" json:"alias"`     // Alias form (e.g., "bitcoin", "btcusd")
	CreatedAt time.Time `gorm:"default:CURRENT_TIMESTAMP" json:"created_at"`
}

// TableName specifies the table name for CryptoKeywordAlias
func (CryptoKeywordAlias) TableName() string {
	return "crypto_keyword_aliases"
}
