package services

import (
	"log"
	"strings"
	"time"

	"custom-backend/internal/database"
	"custom-backend/internal/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// CryptoAliasService handles crypto keyword normalization and deduplication
type CryptoAliasService struct {
	db *database.Database
}

// NewCryptoAliasService creates a new CryptoAliasService instance
func NewCryptoAliasService(db *database.Database) *CryptoAliasService {
	return &CryptoAliasService{
		db: db,
	}
}

// NormalizeQuery normalizes a search query by looking up crypto keyword aliases
// If an alias is found, returns the canonical form. Otherwise, returns the query as-is (lowercased and trimmed)
func (s *CryptoAliasService) NormalizeQuery(query string) string {
	// Normalize input: trim whitespace and convert to lowercase
	normalized := strings.TrimSpace(strings.ToLower(query))
	
	if normalized == "" {
		return normalized
	}

	// Look up the alias in the database
	var alias models.CryptoKeywordAlias
	err := s.db.DB.Where("alias = ?", normalized).First(&alias).Error
	
	if err == nil {
		// Found an alias mapping, return the canonical form
		log.Printf("[CRYPTO ALIAS] Normalized '%s' -> '%s'", query, alias.Canonical)
		return alias.Canonical
	}
	
	if err != gorm.ErrRecordNotFound {
		// Log unexpected errors (but still return normalized query)
		log.Printf("[CRYPTO ALIAS] Error looking up alias for '%s': %v", query, err)
	}
	
	// No alias found, return the normalized query as-is
	return normalized
}

// ShouldLogSearch checks if a search should be logged based on deduplication rules
// Returns true if the search should be logged, false if it's a duplicate within the time window
// Deduplication rules:
// - Guest users (no userID): always log
// - Authenticated users: skip if same normalized_query was searched within last 10 minutes
func (s *CryptoAliasService) ShouldLogSearch(userID *uuid.UUID, normalizedQuery string) bool {
	// Guest users - always log
	if userID == nil {
		return true
	}
	
	// For authenticated users, check if they searched this normalized query recently
	timeWindow := time.Now().Add(-10 * time.Minute)
	
	var count int64
	err := s.db.DB.Model(&models.SearchQuery{}).
		Where("user_id = ? AND normalized_query = ? AND created_at > ?",
			userID, normalizedQuery, timeWindow).
		Count(&count).Error
	
	if err != nil {
		log.Printf("[CRYPTO ALIAS] Error checking duplicate search: %v", err)
		return true // On error, allow the log
	}
	
	if count > 0 {
		log.Printf("[CRYPTO ALIAS] Skipping duplicate search for user %s, query '%s' (found %d recent searches)",
			userID.String(), normalizedQuery, count)
		return false
	}
	
	return true
}

// GetAliasesForCanonical returns all aliases for a given canonical keyword
// Useful for admin/debug purposes
func (s *CryptoAliasService) GetAliasesForCanonical(canonical string) ([]models.CryptoKeywordAlias, error) {
	var aliases []models.CryptoKeywordAlias
	err := s.db.DB.Where("canonical = ?", strings.ToLower(canonical)).
		Order("alias ASC").
		Find(&aliases).Error
	
	return aliases, err
}

// GetAllCanonicals returns a list of all canonical keywords
// Useful for admin/debug purposes
func (s *CryptoAliasService) GetAllCanonicals() ([]string, error) {
	var canonicals []string
	err := s.db.DB.Model(&models.CryptoKeywordAlias{}).
		Distinct("canonical").
		Order("canonical ASC").
		Pluck("canonical", &canonicals).Error
	
	return canonicals, err
}
