package models

import (
	"time"

	"github.com/google/uuid"
)

// SearchQuery represents a search query made by a user
type SearchQuery struct {
	ID              uuid.UUID  `gorm:"type:uuid;primary_key;default:gen_random_uuid()" json:"id"`
	Query           string     `gorm:"type:text;not null" json:"query"` // DEPRECATED: kept for backward compatibility
	RawQuery        string     `gorm:"type:text" json:"raw_query"`      // The original query as entered by user
	NormalizedQuery string     `gorm:"type:text" json:"normalized_query"` // Normalized query (may be mapped via aliases)
	UserID          *uuid.UUID `gorm:"type:uuid" json:"user_id,omitempty"`
	SearchType      string     `gorm:"type:varchar(20);not null;default:'general'" json:"search_type"`
	ResultsCount    int        `gorm:"default:0" json:"results_count"`
	CreatedAt       time.Time  `gorm:"default:CURRENT_TIMESTAMP" json:"created_at"`
}

// TableName specifies the table name for SearchQuery
func (SearchQuery) TableName() string {
	return "search_queries"
}

// TrendingSearch represents aggregated trending search data
type TrendingSearch struct {
	Query string `json:"query"`
	Count int64  `json:"count"`
	Trend string `json:"trend"` // percentage growth/decline
}

// TrendingSearchesResponse represents the API response for trending searches
type TrendingSearchesResponse struct {
	Searches  []TrendingSearch `json:"searches"`
	UpdatedAt time.Time        `json:"updated_at"`
}
