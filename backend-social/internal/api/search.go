package api

import (
	"fmt"
	"log"
	"strings"
	"time"

	"custom-backend/internal/database"
	"custom-backend/internal/models"
	"custom-backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

type SearchHandler struct {
	db                *database.Database
	cryptoAliasService *services.CryptoAliasService
}

func NewSearchHandler(db *database.Database, cryptoAliasService *services.CryptoAliasService) *SearchHandler {
	return &SearchHandler{
		db:                db,
		cryptoAliasService: cryptoAliasService,
	}
}

// SearchPostsRequest represents the search query parameters
type SearchPostsRequest struct {
	Query       string `query:"q"`            // Text search query
	Author      string `query:"author"`       // Author username
	Category    string `query:"category"`     // Post category
	Symbol      string `query:"symbol"`       // Trading symbol (BTC, ETH, etc.)
	Tags        string `query:"tags"`         // Comma-separated tags
	DateFrom    string `query:"date_from"`    // ISO 8601 date
	DateTo      string `query:"date_to"`      // ISO 8601 date
	AccessLevel string `query:"access_level"` // free, pay-per-post, subscribers-only, etc.
	MinLikes    int    `query:"min_likes"`    // Minimum likes count
	MinViews    int    `query:"min_views"`    // Minimum views count
	HasMedia    string `query:"has_media"`    // true/false/any
	MediaType   string `query:"media_type"`   // image, video, document, any
	SortBy      string `query:"sort_by"`      // relevance, date, likes, views
	SortOrder   string `query:"sort_order"`   // asc, desc
	Page        int    `query:"page"`         // Page number (default: 1)
	Limit       int    `query:"limit"`        // Results per page (default: 20, max: 100)
}

// SearchPostsResponse represents the search results
type SearchPostsResponse struct {
	Posts      []models.PostResponse `json:"posts"`
	Total      int64                 `json:"total"`
	Page       int                   `json:"page"`
	Limit      int                   `json:"limit"`
	TotalPages int                   `json:"total_pages"`
}

// SearchPosts handles POST search with filters
func (h *SearchHandler) SearchPosts(c *fiber.Ctx) error {
	var req SearchPostsRequest
	if err := c.QueryParser(&req); err != nil {
		log.Printf("[SEARCH DEBUG] Failed to parse query: %v", err)
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid query parameters",
		})
	}

	// DEBUG: Log all incoming parameters
	log.Printf("[SEARCH DEBUG] Incoming request - Query: '%s', Author: '%s', Category: '%s', Symbol: '%s', SortBy: '%s', Page: %d, Limit: %d",
		req.Query, req.Author, req.Category, req.Symbol, req.SortBy, req.Page, req.Limit)

	// Set defaults
	if req.Page < 1 {
		req.Page = 1
	}
	if req.Limit < 1 {
		req.Limit = 20
	}
	if req.Limit > 100 {
		req.Limit = 100
	}
	if req.SortBy == "" {
		req.SortBy = "date"
	}
	if req.SortOrder == "" {
		req.SortOrder = "desc"
	}

	// Get current user if authenticated
	var currentUserID *uuid.UUID
	userID := c.Locals("userID")
	if userID != nil {
		if uid, ok := userID.(uuid.UUID); ok {
			currentUserID = &uid
		}
	}

	// Build query
	query := h.db.DB.Model(&models.Post{}).
		Preload("User").
		Preload("Media")

	// Filter out deleted posts
	query = query.Where("is_deleted = ? OR is_deleted IS NULL", false)

	// Only show public posts or posts from followed users if not authenticated
	// If authenticated, show public posts + posts from followed users
	if currentUserID == nil {
		query = query.Where("visibility = ?", "public")
	} else {
		// Show public posts or posts from users the current user follows
		query = query.Where("visibility = ? OR user_id IN (SELECT following_id FROM follows WHERE follower_id = ?)", "public", currentUserID)
	}

	// Text search (full-text search on content) - теперь опциональный
	if req.Query != "" {
		searchTerm := "%" + strings.ToLower(req.Query) + "%"
		query = query.Where("LOWER(content) LIKE ? OR LOWER(content_html) LIKE ?", searchTerm, searchTerm)
		log.Printf("[SEARCH DEBUG] Applying text search filter: %s", searchTerm)
	}

	// Author filter
	if req.Author != "" {
		query = query.Joins("JOIN users ON users.id = posts.user_id").
			Where("users.username = ?", req.Author)
	}

	// Category filter (case-insensitive)
	if req.Category != "" {
		query = query.Where("LOWER(category) = LOWER(?)", req.Category)
		log.Printf("[SEARCH DEBUG] Applying category filter (case-insensitive): %s", req.Category)
	}

	// Symbol filter (search in metadata JSONB)
	if req.Symbol != "" {
		query = query.Where("metadata->>'symbol' = ?", strings.ToUpper(req.Symbol))
	}

	// Tags filter (search in comma-separated tags string)
	if req.Tags != "" {
		tagsList := strings.Split(req.Tags, ",")
		for _, tag := range tagsList {
			tag = strings.TrimSpace(tag)
			if tag != "" {
				query = query.Where("tags LIKE ?", "%"+tag+"%")
			}
		}
	}

	// Date range filters
	if req.DateFrom != "" {
		dateFrom, err := time.Parse(time.RFC3339, req.DateFrom)
		if err == nil {
			query = query.Where("posts.created_at >= ?", dateFrom)
		}
	}
	if req.DateTo != "" {
		dateTo, err := time.Parse(time.RFC3339, req.DateTo)
		if err == nil {
			query = query.Where("posts.created_at <= ?", dateTo)
		}
	}

	// Access level filter
	if req.AccessLevel != "" {
		query = query.Where("access_level = ?", req.AccessLevel)
	}

	// Minimum likes filter
	if req.MinLikes > 0 {
		query = query.Where("likes_count >= ?", req.MinLikes)
	}

	// Minimum views filter
	if req.MinViews > 0 {
		query = query.Where("views_count >= ?", req.MinViews)
	}

	// Media filter
	if req.HasMedia == "true" {
		query = query.Where("EXISTS (SELECT 1 FROM media WHERE media.post_id = posts.id)")
	} else if req.HasMedia == "false" {
		query = query.Where("NOT EXISTS (SELECT 1 FROM media WHERE media.post_id = posts.id)")
	}

	// Media type filter
	if req.MediaType != "" && req.MediaType != "any" {
		query = query.Where("EXISTS (SELECT 1 FROM media WHERE media.post_id = posts.id AND media.media_type = ?)", req.MediaType)
	}

	// Count total results
	var total int64
	if err := query.Count(&total).Error; err != nil {
		log.Printf("[SEARCH DEBUG] Failed to count posts: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to count posts",
		})
	}
	log.Printf("[SEARCH DEBUG] Found %d total results", total)

	// Apply sorting
	switch req.SortBy {
	case "likes":
		query = query.Order(fmt.Sprintf("likes_count %s", req.SortOrder))
	case "views":
		query = query.Order(fmt.Sprintf("views_count %s", req.SortOrder))
	case "relevance":
		// For relevance, prioritize posts with more engagement
		if req.SortOrder == "desc" {
			query = query.Order("(likes_count + retweets_count + replies_count) DESC")
		} else {
			query = query.Order("(likes_count + retweets_count + replies_count) ASC")
		}
	case "date":
		fallthrough
	default:
		query = query.Order(fmt.Sprintf("posts.created_at %s", req.SortOrder))
	}

	// Apply pagination
	offset := (req.Page - 1) * req.Limit
	query = query.Offset(offset).Limit(req.Limit)

	// Execute query
	var posts []models.Post
	if err := query.Find(&posts).Error; err != nil {
		log.Printf("[SEARCH DEBUG] Failed to fetch posts: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch posts",
		})
	}
	log.Printf("[SEARCH DEBUG] Fetched %d posts from database", len(posts))

	// Convert to response format and check user interactions
	postResponses := make([]models.PostResponse, 0, len(posts))
	for _, post := range posts {
		// Initialize media array (empty if no media)
		media := post.Media
		if media == nil {
			media = []models.Media{}
		}
		
		postResp := models.PostResponse{
			ID:             post.ID,
			UserID:         post.UserID,
			Content:        post.Content,
			ContentWarning: post.ContentWarning,
			Visibility:     post.Visibility,
			IsPaid:         post.IsPaid,
			Price:          post.Price,
			ReplyToID:      post.ReplyToID,
			RootPostID:     post.RootPostID,
			LikesCount:     post.LikesCount,
			RetweetsCount:  post.RetweetsCount,
			RepliesCount:   post.RepliesCount,
			ViewsCount:     post.ViewsCount,
			Metadata:       post.Metadata,
			CreatedAt:      post.CreatedAt,
			UpdatedAt:      post.UpdatedAt,
			User:           post.User.ToPublic(),
			Media:          media,
			IsLiked:        false,
			IsRetweeted:    false,
			IsBookmarked:   false,
		}

		// Check if current user has interacted with this post
		if currentUserID != nil {
			var likeCount int64
			h.db.DB.Model(&models.Like{}).
				Where("user_id = ? AND post_id = ?", currentUserID, post.ID).
				Count(&likeCount)
			postResp.IsLiked = likeCount > 0

			var retweetCount int64
			h.db.DB.Model(&models.Retweet{}).
				Where("user_id = ? AND post_id = ?", currentUserID, post.ID).
				Count(&retweetCount)
			postResp.IsRetweeted = retweetCount > 0

			var bookmarkCount int64
			h.db.DB.Model(&models.Bookmark{}).
				Where("user_id = ? AND post_id = ?", currentUserID, post.ID).
				Count(&bookmarkCount)
			postResp.IsBookmarked = bookmarkCount > 0
		}

		postResponses = append(postResponses, postResp)
	}

	// Calculate total pages
	totalPages := int(total) / req.Limit
	if int(total)%req.Limit > 0 {
		totalPages++
	}

	log.Printf("[SEARCH DEBUG] Returning response - Posts: %d, Total: %d, Page: %d, TotalPages: %d",
		len(postResponses), total, req.Page, totalPages)

	// NOTE: Search logging removed from here - now only logged via explicit /api/search/log endpoint
	// Frontend calls that endpoint only on user confirmation (Enter, search icon click, suggestion click)

	return c.JSON(SearchPostsResponse{
		Posts:      postResponses,
		Total:      total,
		Page:       req.Page,
		Limit:      req.Limit,
		TotalPages: totalPages,
	})
}

// SearchUsersRequest represents the user search query parameters
type SearchUsersRequest struct {
	Query     string `query:"q"`          // Text search query (username, display_name)
	SortBy    string `query:"sort_by"`    // followers, posts, recent
	SortOrder string `query:"sort_order"` // asc, desc
	Page      int    `query:"page"`       // Page number (default: 1)
	Limit     int    `query:"limit"`      // Results per page (default: 20, max: 100)
}

// SearchUsersResponse represents the user search results
type SearchUsersResponse struct {
	Users      []models.PublicUser `json:"users"`
	Total      int64               `json:"total"`
	Page       int                 `json:"page"`
	Limit      int                 `json:"limit"`
	TotalPages int                 `json:"total_pages"`
}

// SearchUsers handles user search by username
func (h *SearchHandler) SearchUsers(c *fiber.Ctx) error {
	var req SearchUsersRequest
	if err := c.QueryParser(&req); err != nil {
		log.Printf("[USER SEARCH DEBUG] Failed to parse query: %v", err)
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid query parameters",
		})
	}

	// DEBUG: Log all incoming parameters
	log.Printf("[USER SEARCH DEBUG] Incoming request - Query: '%s', SortBy: '%s', Page: %d, Limit: %d",
		req.Query, req.SortBy, req.Page, req.Limit)

	// Set defaults
	if req.Page < 1 {
		req.Page = 1
	}
	if req.Limit < 1 {
		req.Limit = 20
	}
	if req.Limit > 100 {
		req.Limit = 100
	}
	if req.SortBy == "" {
		req.SortBy = "followers"
	}
	if req.SortOrder == "" {
		req.SortOrder = "desc"
	}

	// Build query
	query := h.db.DB.Model(&models.User{}).
		Where("is_deleted = ?", false)

	// Text search on username and display_name
	if req.Query != "" {
		searchTerm := "%" + strings.ToLower(req.Query) + "%"
		query = query.Where("LOWER(username) LIKE ? OR LOWER(display_name) LIKE ?", searchTerm, searchTerm)
		log.Printf("[USER SEARCH DEBUG] Applying text search filter: %s", searchTerm)
	}

	// Count total results
	var total int64
	if err := query.Count(&total).Error; err != nil {
		log.Printf("[USER SEARCH DEBUG] Failed to count users: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to count users",
		})
	}
	log.Printf("[USER SEARCH DEBUG] Found %d total results", total)

	// Apply sorting
	switch req.SortBy {
	case "posts":
		query = query.Order(fmt.Sprintf("posts_count %s", req.SortOrder))
	case "recent":
		query = query.Order(fmt.Sprintf("created_at %s", req.SortOrder))
	case "followers":
		fallthrough
	default:
		query = query.Order(fmt.Sprintf("followers_count %s", req.SortOrder))
	}

	// Apply pagination
	offset := (req.Page - 1) * req.Limit
	query = query.Offset(offset).Limit(req.Limit)

	// Execute query
	var users []models.User
	if err := query.Find(&users).Error; err != nil {
		log.Printf("[USER SEARCH DEBUG] Failed to fetch users: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch users",
		})
	}
	log.Printf("[USER SEARCH DEBUG] Fetched %d users from database", len(users))

	// Convert to public format
	publicUsers := make([]models.PublicUser, 0, len(users))
	for _, user := range users {
		publicUsers = append(publicUsers, user.ToPublic())
	}

	// Calculate total pages
	totalPages := int(total) / req.Limit
	if int(total)%req.Limit > 0 {
		totalPages++
	}

	log.Printf("[USER SEARCH DEBUG] Returning response - Users: %d, Total: %d, Page: %d, TotalPages: %d",
		len(publicUsers), total, req.Page, totalPages)

	// NOTE: Search logging removed from here - now only logged via explicit /api/search/log endpoint
	// Frontend calls that endpoint only on user confirmation (Enter, search icon click, suggestion click)

	return c.JSON(SearchUsersResponse{
		Users:      publicUsers,
		Total:      total,
		Page:       req.Page,
		Limit:      req.Limit,
		TotalPages: totalPages,
	})
}

// LogSearchQuery logs a search query to the database with normalization and deduplication
func (h *SearchHandler) LogSearchQuery(query string, searchType string, resultsCount int, userID *uuid.UUID) error {
	if query == "" || len(query) < 2 {
		return nil // Skip logging very short or empty queries
	}

	// Store the raw query (as user entered)
	rawQuery := strings.TrimSpace(query)
	
	// Normalize query using crypto alias service (maps aliases to canonical forms)
	normalizedQuery := h.cryptoAliasService.NormalizeQuery(rawQuery)
	
	// Check if we should log this search (dedupe: 10 min window for authenticated users)
	if !h.cryptoAliasService.ShouldLogSearch(userID, normalizedQuery) {
		log.Printf("[SEARCH] Skipping duplicate search: raw='%s', normalized='%s'", rawQuery, normalizedQuery)
		return nil
	}

	// Create search query record with both raw and normalized queries
	searchQuery := models.SearchQuery{
		Query:           rawQuery,           // Keep old field for backward compatibility
		RawQuery:        rawQuery,           // User's original input
		NormalizedQuery: normalizedQuery,    // Canonical form (used for popularity counting)
		SearchType:      searchType,
		ResultsCount:    resultsCount,
		UserID:          userID,
	}

	if err := h.db.DB.Create(&searchQuery).Error; err != nil {
		log.Printf("[SEARCH] Failed to log search query: %v", err)
		return err
	}

	log.Printf("[SEARCH] Logged search: raw='%s', normalized='%s', type='%s'", rawQuery, normalizedQuery, searchType)
	return nil
}

// LogSearchRequest represents the request body for logging a search
type LogSearchRequest struct {
	Query string `json:"query"`
}

// LogSearchQueryEndpoint handles POST /api/search/log endpoint
// This allows frontend to explicitly log searches when user confirms (Enter, icon click, etc.)
func (h *SearchHandler) LogSearchQueryEndpoint(c *fiber.Ctx) error {
	var req LogSearchRequest
	if err := c.BodyParser(&req); err != nil {
		log.Printf("[SEARCH LOG] Failed to parse request body: %v", err)
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "Invalid request body",
		})
	}

	// Validate query length
	if len(strings.TrimSpace(req.Query)) < 2 {
		log.Printf("[SEARCH LOG] Query too short: '%s'", req.Query)
		return c.JSON(fiber.Map{
			"success": false,
			"message": "Query must be at least 2 characters",
		})
	}

	// Get current user if authenticated (optional)
	var currentUserID *uuid.UUID
	userID := c.Locals("userID")
	if userID != nil {
		if uid, ok := userID.(uuid.UUID); ok {
			currentUserID = &uid
		}
	}

	// Log the search query
	// Note: We use "general" as search_type since we don't know if it will be posts or users
	// The actual SearchPosts/SearchUsers will log with specific types
	err := h.LogSearchQuery(req.Query, "general", 0, currentUserID)
	if err != nil {
		log.Printf("[SEARCH LOG] Failed to log query: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"success": false,
			"message": "Failed to log search query",
		})
	}

	log.Printf("[SEARCH LOG] Successfully logged query: '%s'", req.Query)
	return c.JSON(fiber.Map{
		"success": true,
		"message": "Search query logged successfully",
	})
}

// PopularSearchResult represents a simple popular search result
type PopularSearchResult struct {
	Query string `json:"query"`
	Total int64  `json:"total"`
}

// GetPopularSearches returns the most searched queries in the last 24 hours
// Uses normalized_query to aggregate crypto aliases (e.g., btc + bitcoin + btcusd = "btc")
func (h *SearchHandler) GetPopularSearches(c *fiber.Ctx) error {
	// Fixed 24-hour window
	timeThreshold := time.Now().Add(-24 * time.Hour)

	// Get top 10 popular searches
	limit := 10

	type QueryCount struct {
		Query string
		Count int64
	}

	var results []QueryCount
	if err := h.db.DB.Model(&models.SearchQuery{}).
		Select("COALESCE(normalized_query, query) as query, COUNT(*) as count").
		Where("created_at >= ?", timeThreshold).
		Where("LENGTH(COALESCE(normalized_query, query)) >= 2"). // Filter out very short queries
		Group("COALESCE(normalized_query, query)").
		Order("count DESC").
		Limit(limit).
		Scan(&results).Error; err != nil {
		log.Printf("[POPULAR SEARCHES] Failed to fetch popular searches: %v", err)
		// Return empty results instead of error if table doesn't exist
		return c.JSON([]PopularSearchResult{})
	}

	// Convert to response format
	popularSearches := make([]PopularSearchResult, 0, len(results))
	for _, result := range results {
		popularSearches = append(popularSearches, PopularSearchResult{
			Query: result.Query,
			Total: result.Count,
		})
	}

	log.Printf("[POPULAR SEARCHES] Returning %d popular searches for last 24 hours (using normalized queries)", len(popularSearches))

	return c.JSON(popularSearches)
}

// GetTrendingSearches returns the most popular search queries with trend analysis
// Uses normalized_query to aggregate crypto aliases (e.g., btc + bitcoin + btcusd = "btc")
func (h *SearchHandler) GetTrendingSearches(c *fiber.Ctx) error {
	// Get parameters
	limit := c.QueryInt("limit", 5)
	if limit > 20 {
		limit = 20
	}
	hours := c.QueryInt("hours", 1) // Default: last 1 hour
	if hours > 168 {
		hours = 168 // Max 7 days
	}

	// Calculate time threshold
	timeThreshold := time.Now().Add(-time.Duration(hours) * time.Hour)

	// Aggregate queries by count in the specified time period
	type QueryCount struct {
		Query string
		Count int64
	}

	var currentPeriodResults []QueryCount
	if err := h.db.DB.Model(&models.SearchQuery{}).
		Select("COALESCE(normalized_query, query) as query, COUNT(*) as count").
		Where("created_at >= ?", timeThreshold).
		Group("COALESCE(normalized_query, query)").
		Order("count DESC").
		Limit(limit).
		Scan(&currentPeriodResults).Error; err != nil {
		log.Printf("[TRENDING] Failed to fetch trending searches: %v", err)
		// Return empty results instead of error if table doesn't exist
		return c.JSON(models.TrendingSearchesResponse{
			Searches:  []models.TrendingSearch{},
			UpdatedAt: time.Now(),
		})
	}

	// Calculate trend (compare with previous period)
	previousPeriodStart := timeThreshold.Add(-time.Duration(hours) * time.Hour)
	var previousPeriodCounts map[string]int64 = make(map[string]int64)

	var previousPeriodResults []QueryCount
	if err := h.db.DB.Model(&models.SearchQuery{}).
		Select("COALESCE(normalized_query, query) as query, COUNT(*) as count").
		Where("created_at >= ? AND created_at < ?", previousPeriodStart, timeThreshold).
		Group("COALESCE(normalized_query, query)").
		Scan(&previousPeriodResults).Error; err == nil {
		for _, result := range previousPeriodResults {
			previousPeriodCounts[result.Query] = result.Count
		}
	}

	// Build response with trend calculation
	trendingSearches := make([]models.TrendingSearch, 0, len(currentPeriodResults))
	for _, result := range currentPeriodResults {
		trend := "+100%" // Default for new queries
		if prevCount, exists := previousPeriodCounts[result.Query]; exists && prevCount > 0 {
			percentChange := float64(result.Count-prevCount) / float64(prevCount) * 100
			if percentChange >= 0 {
				trend = fmt.Sprintf("+%.0f%%", percentChange)
			} else {
				trend = fmt.Sprintf("%.0f%%", percentChange)
			}
		}

		trendingSearches = append(trendingSearches, models.TrendingSearch{
			Query: result.Query,
			Count: result.Count,
			Trend: trend,
		})
	}

	log.Printf("[TRENDING] Returning %d trending searches for last %d hours (using normalized queries)", len(trendingSearches), hours)

	return c.JSON(models.TrendingSearchesResponse{
		Searches:  trendingSearches,
		UpdatedAt: time.Now(),
	})
}
