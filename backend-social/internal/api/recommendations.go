package api

import (
	"log"
	"time"

	"custom-backend/internal/database"
	"custom-backend/internal/models"
	"custom-backend/pkg/middleware"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

type RecommendationsHandler struct {
	db *database.Database
}

func NewRecommendationsHandler(db *database.Database) *RecommendationsHandler {
	return &RecommendationsHandler{db: db}
}

// RecommendedUser represents a user recommendation with reasoning
type RecommendedUser struct {
	ID             uuid.UUID `json:"id"`
	Username       string    `json:"username"`
	DisplayName    string    `json:"display_name"`
	AvatarURL      string    `json:"avatar_url"`
	Verified       bool      `json:"verified"`
	FollowersCount int       `json:"followers_count"`
	MutualCount    int       `json:"mutual_count,omitempty"` // Số mutual connections
	Reason         string    `json:"reason,omitempty"`       // Lý do gợi ý
	Score          int       `json:"-"`                      // Internal scoring
}

// GetRecommendedUsers returns intelligent user recommendations
// GET /api/recommendations/users?context_type=home&post_id=xxx&limit=10
func (h *RecommendationsHandler) GetRecommendedUsers(c *fiber.Ctx) error {
	// Get current user (optional - recommendations work for guest too but better when authenticated)
	currentUserID, err := middleware.GetUserID(c)
	isAuthenticated := (err == nil)

	// Parse params
	contextType := c.Query("context_type", "home") // home or post_detail
	postIDStr := c.Query("post_id", "")
	limit := c.QueryInt("limit", 10)
	if limit > 20 {
		limit = 20
	}

	log.Printf("[Recommendations] User: %v, Context: %s, PostID: %s, Limit: %d",
		currentUserID, contextType, postIDStr, limit)

	// Parse post_id if provided
	var postID *uuid.UUID
	if postIDStr != "" {
		if parsed, err := uuid.Parse(postIDStr); err == nil {
			postID = &parsed
		}
	}

	var recommendations []RecommendedUser

	if !isAuthenticated {
		// Guest user: show popular users
		recommendations = h.getPopularUsers(limit)
	} else {
		// Authenticated: use intelligent logic
		recommendations = h.getIntelligentRecommendations(currentUserID, contextType, postID, limit)
	}

	return c.JSON(fiber.Map{
		"users": recommendations,
	})
}

// getIntelligentRecommendations applies prioritized recommendation logic
func (h *RecommendationsHandler) getIntelligentRecommendations(
	currentUserID uuid.UUID,
	contextType string,
	postID *uuid.UUID,
	limit int,
) []RecommendedUser {
	var allRecommendations []RecommendedUser
	seenIDs := make(map[uuid.UUID]bool)

	// Get users already followed by current user (to exclude)
	followedIDs := h.getFollowedUserIDs(currentUserID)
	followedMap := make(map[uuid.UUID]bool)
	for _, id := range followedIDs {
		followedMap[id] = true
	}

	// PRIORITY 1: Mutual Connections (highest priority)
	mutualUsers := h.getMutualConnectionUsers(currentUserID, followedMap, limit*2)
	for _, user := range mutualUsers {
		if !seenIDs[user.ID] && user.ID != currentUserID {
			user.Score += 1000 // Highest priority
			allRecommendations = append(allRecommendations, user)
			seenIDs[user.ID] = true
		}
	}

	// PRIORITY 2: Context-related (if viewing post detail)
	if contextType == "post_detail" && postID != nil {
		contextUsers := h.getContextRelatedUsers(currentUserID, *postID, followedMap, limit)
		for _, user := range contextUsers {
			if !seenIDs[user.ID] && user.ID != currentUserID {
				user.Score += 800 // High priority
				allRecommendations = append(allRecommendations, user)
				seenIDs[user.ID] = true
			}
		}
	}

	// PRIORITY 3: Shared Interests (users posting in categories you interact with)
	interestUsers := h.getSharedInterestUsers(currentUserID, followedMap, limit)
	for _, user := range interestUsers {
		if !seenIDs[user.ID] && user.ID != currentUserID {
			user.Score += 600 // Medium priority
			allRecommendations = append(allRecommendations, user)
			seenIDs[user.ID] = true
		}
	}

	// PRIORITY 4: Fallback - Popular users
	if len(allRecommendations) < limit {
		popularUsers := h.getPopularUsersExcluding(followedMap, seenIDs, currentUserID, limit)
		for _, user := range popularUsers {
			if !seenIDs[user.ID] && user.ID != currentUserID {
				user.Score += 400 // Lower priority
				allRecommendations = append(allRecommendations, user)
				seenIDs[user.ID] = true
			}
		}
	}

	// Sort by score (highest first) and limit
	sortByScore(allRecommendations)
	if len(allRecommendations) > limit {
		allRecommendations = allRecommendations[:limit]
	}

	log.Printf("[Recommendations] Returning %d recommendations", len(allRecommendations))
	return allRecommendations
}

// getMutualConnectionUsers returns users followed by people you follow
func (h *RecommendationsHandler) getMutualConnectionUsers(
	currentUserID uuid.UUID,
	excludeIDs map[uuid.UUID]bool,
	limit int,
) []RecommendedUser {
	type Result struct {
		ID             uuid.UUID
		Username       string
		DisplayName    string
		AvatarURL      string
		Verified       bool
		FollowersCount int
		MutualCount    int64
	}

	var results []Result

	// Users followed by people I follow
	query := `
		SELECT DISTINCT 
			u.id,
			u.username,
			u.display_name,
			u.avatar_url,
			u.verified,
			u.followers_count,
			COUNT(DISTINCT f1.follower_id) as mutual_count
		FROM users u
		JOIN follows f1 ON f1.following_id = u.id
		WHERE f1.follower_id IN (
			SELECT following_id FROM follows WHERE follower_id = $1
		)
		AND u.id != $1
		AND u.is_deleted = false
		GROUP BY u.id, u.username, u.display_name, u.avatar_url, u.verified, u.followers_count
		ORDER BY mutual_count DESC, u.followers_count DESC
		LIMIT $2
	`

	h.db.DB.Raw(query, currentUserID, limit).Scan(&results)

	// Convert to RecommendedUser and filter excluded IDs
	recommendations := make([]RecommendedUser, 0, len(results))
	for _, r := range results {
		if excludeIDs[r.ID] {
			continue
		}
		recommendations = append(recommendations, RecommendedUser{
			ID:             r.ID,
			Username:       r.Username,
			DisplayName:    r.DisplayName,
			AvatarURL:      r.AvatarURL,
			Verified:       r.Verified,
			FollowersCount: r.FollowersCount,
			MutualCount:    int(r.MutualCount),
			Reason:         h.formatMutualReason(int(r.MutualCount)),
		})
	}

	log.Printf("[Recommendations] Found %d mutual connection users", len(recommendations))
	return recommendations
}

// getContextRelatedUsers returns users related to the post being viewed
func (h *RecommendationsHandler) getContextRelatedUsers(
	currentUserID uuid.UUID,
	postID uuid.UUID,
	excludeIDs map[uuid.UUID]bool,
	limit int,
) []RecommendedUser {
	// Get post details
	var post models.Post
	if err := h.db.DB.Preload("User").First(&post, "id = ?", postID).Error; err != nil {
		log.Printf("[Recommendations] Post not found: %v", err)
		return []RecommendedUser{}
	}

	var recommendations []RecommendedUser

	// Add post author if not excluded
	if !excludeIDs[post.UserID] && post.UserID != currentUserID {
		recommendations = append(recommendations, RecommendedUser{
			ID:             post.User.ID,
			Username:       post.User.Username,
			DisplayName:    post.User.DisplayName,
			AvatarURL:      post.User.AvatarURL,
			Verified:       post.User.Verified,
			FollowersCount: post.User.FollowersCount,
			Reason:         "Author of this post",
		})
	}

	// Find users posting in same category or ticker
	category := post.Category
	var ticker string
	if post.Metadata != nil {
		if t, ok := post.Metadata["ticker"].(string); ok {
			ticker = t
		}
	}

	if category != "" || ticker != "" {
		type Result struct {
			ID             uuid.UUID
			Username       string
			DisplayName    string
			AvatarURL      string
			Verified       bool
			FollowersCount int
			PostCount      int64
		}

		var results []Result
		query := `
			SELECT DISTINCT 
				u.id,
				u.username,
				u.display_name,
				u.avatar_url,
				u.verified,
				u.followers_count,
				COUNT(p.id) as post_count
			FROM users u
			JOIN posts p ON p.user_id = u.id
			WHERE (p.category = $1 OR p.metadata->>'ticker' = $2)
			AND p.is_deleted = false
			AND p.created_at >= $3
			AND u.id != $4
			AND u.is_deleted = false
			GROUP BY u.id, u.username, u.display_name, u.avatar_url, u.verified, u.followers_count
			ORDER BY post_count DESC, u.followers_count DESC
			LIMIT $5
		`

		// Look for posts in last 30 days
		since := time.Now().Add(-30 * 24 * time.Hour)
		h.db.DB.Raw(query, category, ticker, since, currentUserID, limit).Scan(&results)

		for _, r := range results {
			if excludeIDs[r.ID] {
				continue
			}
			reason := "Posts about similar topics"
			if ticker != "" {
				reason = "Posts about $" + ticker
			}
			recommendations = append(recommendations, RecommendedUser{
				ID:             r.ID,
				Username:       r.Username,
				DisplayName:    r.DisplayName,
				AvatarURL:      r.AvatarURL,
				Verified:       r.Verified,
				FollowersCount: r.FollowersCount,
				Reason:         reason,
			})
		}
	}

	log.Printf("[Recommendations] Found %d context-related users", len(recommendations))
	return recommendations
}

// getSharedInterestUsers returns users posting in categories current user interacts with
func (h *RecommendationsHandler) getSharedInterestUsers(
	currentUserID uuid.UUID,
	excludeIDs map[uuid.UUID]bool,
	limit int,
) []RecommendedUser {
	type Result struct {
		ID             uuid.UUID
		Username       string
		DisplayName    string
		AvatarURL      string
		Verified       bool
		FollowersCount int
		RelevanceScore int64
	}

	var results []Result

	// Find users posting in categories the current user likes or posts in
	query := `
		SELECT DISTINCT 
			u.id,
			u.username,
			u.display_name,
			u.avatar_url,
			u.verified,
			u.followers_count,
			COUNT(p.id) as relevance_score
		FROM users u
		JOIN posts p ON p.user_id = u.id
		WHERE p.category IN (
			-- Categories of posts current user liked
			SELECT DISTINCT p2.category FROM posts p2
			JOIN likes l ON l.post_id = p2.id
			WHERE l.user_id = $1 AND p2.category != ''
			UNION
			-- Categories of posts current user created
			SELECT DISTINCT p3.category FROM posts p3
			WHERE p3.user_id = $1 AND p3.category != ''
		)
		AND p.is_deleted = false
		AND p.created_at >= $2
		AND u.id != $1
		AND u.is_deleted = false
		GROUP BY u.id, u.username, u.display_name, u.avatar_url, u.verified, u.followers_count
		ORDER BY relevance_score DESC, u.followers_count DESC
		LIMIT $3
	`

	// Look for posts in last 30 days
	since := time.Now().Add(-30 * 24 * time.Hour)
	h.db.DB.Raw(query, currentUserID, since, limit).Scan(&results)

	recommendations := make([]RecommendedUser, 0, len(results))
	for _, r := range results {
		if excludeIDs[r.ID] {
			continue
		}
		recommendations = append(recommendations, RecommendedUser{
			ID:             r.ID,
			Username:       r.Username,
			DisplayName:    r.DisplayName,
			AvatarURL:      r.AvatarURL,
			Verified:       r.Verified,
			FollowersCount: r.FollowersCount,
			Reason:         "Posts topics you like",
		})
	}

	log.Printf("[Recommendations] Found %d shared interest users", len(recommendations))
	return recommendations
}

// getPopularUsers returns popular users for guest/fallback
func (h *RecommendationsHandler) getPopularUsers(limit int) []RecommendedUser {
	var users []models.User

	h.db.DB.
		Where("is_deleted = false AND followers_count > ?", 0).
		Order("followers_count DESC, verified DESC").
		Limit(limit).
		Find(&users)

	recommendations := make([]RecommendedUser, len(users))
	for i, u := range users {
		recommendations[i] = RecommendedUser{
			ID:             u.ID,
			Username:       u.Username,
			DisplayName:    u.DisplayName,
			AvatarURL:      u.AvatarURL,
			Verified:       u.Verified,
			FollowersCount: u.FollowersCount,
			Reason:         "Popular on platform",
		}
	}

	return recommendations
}

// getPopularUsersExcluding returns popular users excluding specific IDs
func (h *RecommendationsHandler) getPopularUsersExcluding(
	followedMap, seenMap map[uuid.UUID]bool,
	currentUserID uuid.UUID,
	limit int,
) []RecommendedUser {
	var users []models.User

	h.db.DB.
		Where("is_deleted = false AND followers_count > ? AND id != ?", 0, currentUserID).
		Order("followers_count DESC, verified DESC").
		Limit(limit * 2). // Get more than needed for filtering
		Find(&users)

	recommendations := make([]RecommendedUser, 0, limit)
	for _, u := range users {
		if followedMap[u.ID] || seenMap[u.ID] {
			continue
		}
		recommendations = append(recommendations, RecommendedUser{
			ID:             u.ID,
			Username:       u.Username,
			DisplayName:    u.DisplayName,
			AvatarURL:      u.AvatarURL,
			Verified:       u.Verified,
			FollowersCount: u.FollowersCount,
			Reason:         "Popular on platform",
		})
		if len(recommendations) >= limit {
			break
		}
	}

	return recommendations
}

// Helper: Get list of user IDs that current user follows
func (h *RecommendationsHandler) getFollowedUserIDs(userID uuid.UUID) []uuid.UUID {
	var follows []models.Follow
	h.db.DB.Where("follower_id = ?", userID).Find(&follows)

	ids := make([]uuid.UUID, len(follows))
	for i, f := range follows {
		ids[i] = f.FollowingID
	}
	return ids
}

// Helper: Format mutual connection reason
func (h *RecommendationsHandler) formatMutualReason(count int) string {
	if count == 1 {
		return "Followed by 1 person you follow"
	}
	return "Followed by " + string(rune(count+'0')) + " people you follow"
}

// Helper: Sort recommendations by score (descending)
func sortByScore(recommendations []RecommendedUser) {
	// Simple bubble sort (for small lists this is fine)
	n := len(recommendations)
	for i := 0; i < n-1; i++ {
		for j := 0; j < n-i-1; j++ {
			if recommendations[j].Score < recommendations[j+1].Score {
				recommendations[j], recommendations[j+1] = recommendations[j+1], recommendations[j]
			}
		}
	}
}
