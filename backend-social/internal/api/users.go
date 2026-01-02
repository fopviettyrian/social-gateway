package api

import (
	"log"
	"strings"
	"time"

	"custom-backend/internal/cache"
	"custom-backend/internal/database"
	"custom-backend/internal/models"
	"custom-backend/internal/services"
	"custom-backend/pkg/middleware"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type UsersHandler struct {
	db                  *database.Database
	cache               *cache.Cache
	notificationService *services.NotificationService
}

func NewUsersHandler(db *database.Database, cache *cache.Cache, notificationService *services.NotificationService) *UsersHandler {
	return &UsersHandler{
		db:                  db,
		cache:               cache,
		notificationService: notificationService,
	}
}

// isUserBlocked checks if there's a block relationship between two users (bidirectional)
func (h *UsersHandler) isUserBlocked(currentUserID, targetUserID uuid.UUID) bool {
	var count int64
	h.db.DB.Raw(`
		SELECT COUNT(*) FROM user_blocks 
		WHERE (blocker_id = ? AND blocked_id = ?)
		   OR (blocker_id = ? AND blocked_id = ?)
	`, currentUserID, targetUserID, targetUserID, currentUserID).Scan(&count)
	
	return count > 0
}

// GetMe returns current authenticated user
// GET /api/users/me
func (h *UsersHandler) GetMe(c *fiber.Ctx) error {
	userID, err := middleware.GetUserID(c)
	if err != nil {
		return err
	}

	var user models.User
	if err := h.db.DB.First(&user, "id = ?", userID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(404).JSON(fiber.Map{
				"error": "User not found",
			})
		}
		return c.Status(500).JSON(fiber.Map{
			"error": "Database error",
		})
	}

	return c.JSON(user.ToMe())
}

// GetUser returns user by ID
// GET /api/users/:id
func (h *UsersHandler) GetUser(c *fiber.Ctx) error {
	id := c.Params("id")
	log.Printf("🔍 [GetUser] HIT /api/users/:id with id parameter: '%s'", id)
	userID, err := uuid.Parse(id)
	if err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid user ID",
		})
	}

	// ⭐ BLOCK CHECK: Check if current user is authenticated and if there's a block
	if currentUserID, ok := c.Locals("userID").(uuid.UUID); ok {
		if h.isUserBlocked(currentUserID, userID) {
			log.Printf("🚫 [GetUser] User %s is blocked from viewing user %s", currentUserID, userID)
			return c.Status(403).JSON(fiber.Map{
				"error":   "blocked",
				"message": "You cannot view this profile",
			})
		}
	}

	var user models.User
	if err := h.db.DB.First(&user, "id = ?", userID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(404).JSON(fiber.Map{
				"error": "User not found",
			})
		}
		return c.Status(500).JSON(fiber.Map{
			"error": "Database error",
		})
	}

	return c.JSON(user.ToPublic())
}

// GetUserByUsername returns user by username
// GET /api/users/username/:username
func (h *UsersHandler) GetUserByUsername(c *fiber.Ctx) error {
	username := c.Params("username")

	log.Printf("[GetUserByUsername] Looking up user: %s", username)

	// ⭐ DETAILED AUTH DEBUGGING
	log.Printf("[GetUserByUsername] ========== AUTH DEBUG START ==========")
	log.Printf("[GetUserByUsername] Authorization header: %s", c.Get("Authorization"))
	log.Printf("[GetUserByUsername] Cookie header: %s", c.Get("Cookie"))

	// Check if userID exists in Locals (set by middleware)
	userIDFromLocals := c.Locals("userID")
	log.Printf("[GetUserByUsername] userID in Locals: %v (type: %T)", userIDFromLocals, userIDFromLocals)

	// Get current user ID (if authenticated)
	var currentUserID *uuid.UUID
	if userID, err := middleware.GetUserID(c); err == nil {
		currentUserID = &userID
		log.Printf("[GetUserByUsername] ✅ Authentication SUCCESS: userID=%s", userID)
	} else {
		log.Printf("[GetUserByUsername] ❌ Authentication FAILED: error=%v", err)
	}
	log.Printf("[GetUserByUsername] ========== AUTH DEBUG END ==========")

	var user models.User
	if err := h.db.DB.Where("username = ?", username).First(&user).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			log.Printf("[GetUserByUsername] User not found: %s", username)
			return c.Status(404).JSON(fiber.Map{
				"error": "User not found",
			})
		}
		log.Printf("[GetUserByUsername] Database error for user %s: %v", username, err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Database error",
		})
	}

	log.Printf("[GetUserByUsername] Found user %s (ID: %s)", username, user.ID)

	// ⭐ BLOCK CHECK: Check if there's a block relationship
	if currentUserID != nil {
		if h.isUserBlocked(*currentUserID, user.ID) {
			log.Printf("🚫 [GetUserByUsername] User %s is blocked from viewing user %s", *currentUserID, user.ID)
			return c.Status(403).JSON(fiber.Map{
				"error":   "blocked",
				"message": "You cannot view this profile",
			})
		}
	}

	// ⭐ Check if current user is subscribed to this profile
	isSubscribed := false
	if currentUserID != nil && *currentUserID != user.ID {
		log.Printf("[GetUserByUsername] ========== SUBSCRIPTION CHECK START ==========")
		log.Printf("[GetUserByUsername] Current User ID: %s", currentUserID)
		log.Printf("[GetUserByUsername] Creator User ID: %s", user.ID)
		log.Printf("[GetUserByUsername] Current Time: %s", time.Now().Format(time.RFC3339))

		// First, let's check if ANY subscriptions exist for this user
		var totalSubs int64
		h.db.DB.Model(&models.Subscription{}).
			Where("user_id = ?", currentUserID).
			Count(&totalSubs)
		log.Printf("[GetUserByUsername] Total subscriptions by this user: %d", totalSubs)

		// Check ALL subscriptions for this specific creator (without time/status filters)
		var allCreatorSubs int64
		h.db.DB.Model(&models.Subscription{}).
			Where("user_id = ? AND creator_id = ?", currentUserID, user.ID).
			Count(&allCreatorSubs)
		log.Printf("[GetUserByUsername] All subscriptions to this creator (no filters): %d", allCreatorSubs)

		// If there are subscriptions, let's see their details
		if allCreatorSubs > 0 {
			var subs []models.Subscription
			h.db.DB.Model(&models.Subscription{}).
				Where("user_id = ? AND creator_id = ?", currentUserID, user.ID).
				Find(&subs)

			for _, sub := range subs {
				log.Printf("[GetUserByUsername] Found subscription: ID=%s, Status=%s, CurrentPeriodEnd=%s, IsExpired=%v",
					sub.ID, sub.Status, sub.CurrentPeriodEnd.Format(time.RFC3339), sub.CurrentPeriodEnd.Before(time.Now()))
			}
		}

		// Now the actual check with all filters
		var count int64
		// IMPORTANT: column name in DB is 'user_id', not 'subscriber_id' (see models/monetization.go)
		err := h.db.DB.Model(&models.Subscription{}).
			Where("user_id = ? AND creator_id = ? AND status = ? AND current_period_end > ?",
				currentUserID, user.ID, "active", time.Now()).
			Count(&count).Error

		if err != nil {
			log.Printf("[GetUserByUsername] ❌ ERROR checking subscription: %v", err)
		} else {
			log.Printf("[GetUserByUsername] ✅ Active subscription count: %d", count)
			isSubscribed = count > 0
		}

		log.Printf("[GetUserByUsername] FINAL RESULT: is_subscribed=%v", isSubscribed)
		log.Printf("[GetUserByUsername] ========== SUBSCRIPTION CHECK END ==========")
	} else {
		if currentUserID == nil {
			log.Printf("[GetUserByUsername] ⚠️  No subscription check: user is not authenticated")
		} else {
			log.Printf("[GetUserByUsername] ⚠️  No subscription check: viewing own profile")
		}
	}

	// ⭐ Calculate content stats dynamically (excluding deleted posts)
	postsCount := h.calculatePostsCount(user.ID)
	photosCount := h.calculatePhotosCount(user.ID)
	videosCount := h.calculateVideosCount(user.ID)
	premiumPostsCount := h.calculatePremiumPostsCount(user.ID)

	// Build response with paywall fields
	response := fiber.Map{
		"id":                 user.ID,
		"username":           user.Username,
		"display_name":       user.DisplayName,
		"first_name":         user.FirstName,
		"last_name":          user.LastName,
		"bio":                user.Bio,
		"location":           user.Location,
		"website":            user.Website,
		"role":               user.Role,
		"sectors":            user.Sectors,
		"avatar_url":         user.AvatarURL,
		"header_url":         user.HeaderURL,
		"verified":           user.Verified,
		"subscription_price": user.SubscriptionPrice,
		"followers_count":    user.FollowersCount,
		"following_count":    user.FollowingCount,
		"posts_count":        postsCount,
		"private_account":    user.PrivateAccount,
		// ⭐ Paywall fields
		"is_profile_private":               user.IsProfilePrivate,
		"is_subscribed":                    isSubscribed,
		"subscription_discount_price":      user.SubscriptionDiscountPrice,
		"subscription_discount_percentage": user.SubscriptionDiscountPercentage,
		"subscription_discount_days":       user.SubscriptionDiscountDays,
		"photos_count":                     photosCount,
		"videos_count":                     videosCount,
		"premium_posts_count":              premiumPostsCount,
		"created_at":                       user.CreatedAt,
	}

	if user.LastActiveAt != nil {
		response["last_active_at"] = user.LastActiveAt
	}

	return c.JSON(response)
}

// Helper: Calculate posts count (excluding deleted)
func (h *UsersHandler) calculatePostsCount(userID uuid.UUID) int {
	var count int64
	h.db.DB.Model(&models.Post{}).
		Where("user_id = ? AND reply_to_id IS NULL AND news_id IS NULL AND is_deleted = ?", userID, false).
		Count(&count)
	return int(count)
}

// Helper: Calculate photos count
func (h *UsersHandler) calculatePhotosCount(userID uuid.UUID) int {
	var count int64
	h.db.DB.Table("posts").
		Joins("JOIN media ON media.post_id = posts.id").
		Where("posts.user_id = ? AND posts.is_deleted = ? AND media.type = ?", userID, false, "image").
		Count(&count)
	return int(count)
}

// Helper: Calculate videos count
func (h *UsersHandler) calculateVideosCount(userID uuid.UUID) int {
	var count int64
	h.db.DB.Table("posts").
		Joins("JOIN media ON media.post_id = posts.id").
		Where("posts.user_id = ? AND posts.is_deleted = ? AND media.type = ?", userID, false, "video").
		Count(&count)
	return int(count)
}

// Helper: Calculate premium posts count
func (h *UsersHandler) calculatePremiumPostsCount(userID uuid.UUID) int {
	var count int64
	h.db.DB.Model(&models.Post{}).
		Where("user_id = ? AND is_deleted = ? AND price_cents > ?", userID, false, 0).
		Count(&count)
	return int(count)
}

// UpdateProfile updates current user's profile
// PATCH /api/users/me
func (h *UsersHandler) UpdateProfile(c *fiber.Ctx) error {
	userID, err := middleware.GetUserID(c)
	if err != nil {
		return err
	}

	type UpdateRequest struct {
		Username                     *string  `json:"username"`
		FirstName                    *string  `json:"first_name"`
		LastName                     *string  `json:"last_name"`
		DisplayName                  *string  `json:"display_name"`
		Bio                          *string  `json:"bio"`
		Location                     *string  `json:"location"`
		Website                      *string  `json:"website"`
		Role                         *string  `json:"role"`
		Sectors                      *string  `json:"sectors"` // JSON array as string
		AvatarURL                    *string  `json:"avatar_url"`
		HeaderURL                    *string  `json:"header_url"`
		SubscriptionPrice            *float64 `json:"subscription_price"`
		PrivateAccount               *bool    `json:"private_account"`
		AllowComments                *bool    `json:"allow_comments"`
		IsProfilePrivate             *bool    `json:"is_profile_private"` // ⭐ Paywall field
		SubscriptionDiscountPrice    *int     `json:"subscription_discount_price"` // ⭐ In cents
		SubscriptionDiscountPercentage *int     `json:"subscription_discount_percentage"` // ⭐ 0-100
		SubscriptionDiscountDays     *int     `json:"subscription_discount_days"` // ⭐ Duration
	}

	var req UpdateRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Get user
	var user models.User
	if err := h.db.DB.First(&user, "id = ?", userID).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{
			"error": "User not found",
		})
	}

	// Check username change restrictions (Twitter-like: 3 free changes, then once per week)
	if req.Username != nil && *req.Username != user.Username {
		// Check if username is already taken
		var existingUser models.User
		if err := h.db.DB.Where("username = ? AND id != ?", *req.Username, userID).First(&existingUser).Error; err == nil {
			return c.Status(400).JSON(fiber.Map{
				"error": "Username already taken",
			})
		}

		// Check change limits
		if user.UsernameChangesCount >= 3 {
			// After 3 changes, only allow once per week
			if user.LastUsernameChangeAt != nil {
				weekAgo := time.Now().Add(-7 * 24 * time.Hour)
				if user.LastUsernameChangeAt.After(weekAgo) {
					// Calculate hours until next change allowed
					nextChangeTime := user.LastUsernameChangeAt.Add(7 * 24 * time.Hour)
					hoursLeft := int(time.Until(nextChangeTime).Hours())
					daysLeft := hoursLeft / 24
					hoursLeft = hoursLeft % 24

					return c.Status(400).JSON(fiber.Map{
						"error": fiber.Map{
							"message":        "Username can only be changed once per week after 3 changes",
							"days_left":      daysLeft,
							"hours_left":     hoursLeft,
							"next_change_at": nextChangeTime.Format(time.RFC3339),
						},
					})
				}
			}
		}
	}

	// Update fields
	updates := make(map[string]interface{})
	if req.Username != nil && *req.Username != user.Username {
		updates["username"] = *req.Username
		updates["username_changes_count"] = user.UsernameChangesCount + 1
		now := time.Now()
		updates["last_username_change_at"] = &now
	}
	if req.FirstName != nil {
		updates["first_name"] = *req.FirstName
	}
	if req.LastName != nil {
		updates["last_name"] = *req.LastName
	}
	if req.DisplayName != nil {
		updates["display_name"] = *req.DisplayName
	}
	if req.Bio != nil {
		updates["bio"] = *req.Bio
	}
	if req.Location != nil {
		updates["location"] = *req.Location
	}
	if req.Website != nil {
		updates["website"] = *req.Website
	}
	if req.Role != nil {
		updates["role"] = *req.Role
	}
	if req.Sectors != nil {
		updates["sectors"] = *req.Sectors
	}
	if req.AvatarURL != nil {
		log.Printf("[UpdateProfile] Updating avatar_url for user %s: %s", userID, *req.AvatarURL)
		updates["avatar_url"] = *req.AvatarURL
	}
	if req.HeaderURL != nil {
		log.Printf("[UpdateProfile] Updating header_url for user %s: %s", userID, *req.HeaderURL)
		updates["header_url"] = *req.HeaderURL
	}
	if req.SubscriptionPrice != nil {
		updates["subscription_price"] = *req.SubscriptionPrice
	}
	if req.PrivateAccount != nil {
		updates["private_account"] = *req.PrivateAccount
	}
	if req.AllowComments != nil {
		updates["allow_comments"] = *req.AllowComments
	}
	// ⭐ Handle private profile toggle
	if req.IsProfilePrivate != nil {
		log.Printf("[UpdateProfile] Updating is_profile_private for user %s: %v", userID, *req.IsProfilePrivate)
		updates["is_profile_private"] = *req.IsProfilePrivate
	}
	// ⭐ Handle subscription discount price
	if req.SubscriptionDiscountPrice != nil {
		log.Printf("[UpdateProfile] Updating subscription_discount_price for user %s: %d cents", userID, *req.SubscriptionDiscountPrice)
		updates["subscription_discount_price"] = *req.SubscriptionDiscountPrice
	}
	// ⭐ Handle subscription discount percentage
	if req.SubscriptionDiscountPercentage != nil {
		log.Printf("[UpdateProfile] Updating subscription_discount_percentage for user %s: %d%%", userID, *req.SubscriptionDiscountPercentage)
		updates["subscription_discount_percentage"] = *req.SubscriptionDiscountPercentage
	}
	// ⭐ Handle subscription discount days
	if req.SubscriptionDiscountDays != nil {
		log.Printf("[UpdateProfile] Updating subscription_discount_days for user %s: %d days", userID, *req.SubscriptionDiscountDays)
		updates["subscription_discount_days"] = *req.SubscriptionDiscountDays
	}

	if len(updates) > 0 {
		log.Printf("[UpdateProfile] Applying updates for user %s: %+v", userID, updates)
		if err := h.db.DB.Model(&user).Updates(updates).Error; err != nil {
			log.Printf("[UpdateProfile] ERROR updating profile for user %s: %v", userID, err)
			return c.Status(500).JSON(fiber.Map{
				"error": "Failed to update profile",
			})
		}
		log.Printf("[UpdateProfile] Profile updated successfully for user %s", userID)
	}

	// Reload user from database
	if err := h.db.DB.First(&user, "id = ?", userID).Error; err != nil {
		log.Printf("[UpdateProfile] ERROR reloading user %s: %v", userID, err)
	} else {
		log.Printf("[UpdateProfile] After reload - user %s: avatar_url=%s, header_url=%s",
			userID, user.AvatarURL, user.HeaderURL)
	}

	return c.JSON(user.ToMe())
}

// GetUserPosts returns posts by user
// GET /api/users/:id/posts
func (h *UsersHandler) GetUserPosts(c *fiber.Ctx) error {
	id := c.Params("id")
	userID, err := uuid.Parse(id)
	if err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid user ID",
		})
	}

	// ⭐ BLOCK CHECK: Check if current user is authenticated and if there's a block
	if currentUserID, ok := c.Locals("userID").(uuid.UUID); ok {
		if h.isUserBlocked(currentUserID, userID) {
			log.Printf("🚫 [GetUserPosts] User %s is blocked from viewing posts of user %s", currentUserID, userID)
			return c.Status(403).JSON(fiber.Map{
				"error":   "blocked",
				"message": "You cannot view this content",
			})
		}
	}

	// Pagination
	limit := c.QueryInt("limit", 20)
	if limit > 100 {
		limit = 100
	}

	var posts []models.Post
	query := h.db.DB.
		Where("user_id = ? AND reply_to_id IS NULL AND news_id IS NULL AND is_deleted = ?", userID, false).
		Preload("User").
		Preload("Media").
		Order("is_pinned DESC, created_at DESC").
		Limit(limit)

	// Optional: filter by max_id for pagination
	if maxID := c.Query("max_id"); maxID != "" {
		if id, err := uuid.Parse(maxID); err == nil {
			query = query.Where("id < ?", id)
		}
	}

	if err := query.Find(&posts).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to fetch posts",
		})
	}

	// DEBUG: Log what we got from DB
	for i := range posts {
		log.Printf("[GetUserPosts] Post %s: AccessLevel=%s, PriceCents=%d",
			posts[i].ID, posts[i].AccessLevel, posts[i].PriceCents)
	}

	// Добавляем информацию о лайках, покупках и подписках текущего пользователя (если авторизован)
	currentUserID := uuid.Nil
	if uid, ok := c.Locals("userID").(uuid.UUID); ok {
		currentUserID = uid
		for i := range posts {
			var like models.Like
			err := h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&like).Error
			posts[i].IsLiked = (err == nil)

			var retweet models.Retweet
			err = h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&retweet).Error
			posts[i].IsRetweeted = (err == nil)

			var bookmark models.Bookmark
			err = h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&bookmark).Error
			posts[i].IsBookmarked = (err == nil)

			// Проверяем покупку поста
			var purchase models.PostPurchase
			err = h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&purchase).Error
			posts[i].IsPurchased = (err == nil)

			// Проверяем подписку на автора
			var subscription models.Subscription
			err = h.db.DB.Where("user_id = ? AND creator_id = ? AND status = ?", currentUserID, posts[i].UserID, "active").First(&subscription).Error
			posts[i].IsSubscriber = (err == nil)

			// Проверяем подписку (follow) на автора для followers-only контента
			var follow models.Follow
			err = h.db.DB.Where("follower_id = ? AND following_id = ?", currentUserID, posts[i].UserID).First(&follow).Error
			posts[i].IsFollower = (err == nil)

			// Добавляем цену поста если это платный пост
			if posts[i].PriceCents > 0 {
				posts[i].PostPrice = float64(posts[i].PriceCents) / 100
			}

			// Добавляем цену подписки автора
			if posts[i].User.SubscriptionPrice > 0 {
				posts[i].User.SubscriptionPriceFormatted = posts[i].User.SubscriptionPrice
			}
		}
	}

	// Конвертируем в DTO для правильной JSON сериализации (camelCase)
	dtos := toPostDTOList(posts, currentUserID)

	return c.JSON(dtos)
}

// GetFollowingForMentions returns users that the current user follows (for @mentions autocomplete)
// GET /api/users/me/following-for-mentions?search=query
func (h *UsersHandler) GetFollowingForMentions(c *fiber.Ctx) error {
	currentUserID, err := middleware.GetUserID(c)
	if err != nil {
		return err
	}

	// Get optional search parameter
	search := c.Query("search", "")

	// Build query to get users that current user follows
	query := h.db.DB.Model(&models.Follow{}).
		Select("users.*").
		Joins("JOIN users ON users.id = follows.following_id").
		Where("follows.follower_id = ?", currentUserID)

	// Apply search filter if provided
	if search != "" {
		searchPattern := "%" + strings.ToLower(search) + "%"
		query = query.Where("LOWER(users.username) LIKE ? OR LOWER(users.display_name) LIKE ?", searchPattern, searchPattern)
	}

	// Limit results to 20 users for autocomplete
	var users []models.User
	if err := query.Limit(20).Find(&users).Error; err != nil {
		log.Printf("[GetFollowingForMentions] Error fetching following users: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to fetch following users",
		})
	}

	// Convert to public users
	publicUsers := make([]models.PublicUser, len(users))
	for i, user := range users {
		publicUsers[i] = user.ToPublic()
	}

	return c.JSON(fiber.Map{
		"users": publicUsers,
	})
}

// ResolveUsernames converts usernames to user IDs (for @ mentions in posts)
// POST /api/users/resolve-usernames
// Body: { "usernames": ["user1", "user2", "user3"] }
// Returns: { "users": [{ "id": "uuid", "username": "user1" }, ...] }
func (h *UsersHandler) ResolveUsernames(c *fiber.Ctx) error {
	// Authentication not required - usernames are public information
	
	type ResolveRequest struct {
		Usernames []string `json:"usernames"`
	}

	var req ResolveRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Validate input
	if len(req.Usernames) == 0 {
		return c.JSON(fiber.Map{
			"users": []fiber.Map{},
		})
	}

	// Limit to prevent abuse
	if len(req.Usernames) > 50 {
		return c.Status(400).JSON(fiber.Map{
			"error": "Too many usernames (max 50)",
		})
	}

	// Normalize usernames (remove @ prefix if present, lowercase)
	normalizedUsernames := make([]string, len(req.Usernames))
	for i, username := range req.Usernames {
		normalizedUsernames[i] = strings.ToLower(strings.TrimPrefix(username, "@"))
	}

	log.Printf("[ResolveUsernames] Resolving %d usernames: %v", len(normalizedUsernames), normalizedUsernames)

	// Query database for users
	var users []models.User
	if err := h.db.DB.Where("LOWER(username) IN ?", normalizedUsernames).
		Select("id", "username").
		Find(&users).Error; err != nil {
		log.Printf("[ResolveUsernames] Error querying users: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to resolve usernames",
		})
	}

	// Build response
	result := make([]fiber.Map, len(users))
	for i, user := range users {
		result[i] = fiber.Map{
			"id":       user.ID.String(),
			"username": user.Username,
		}
	}

	log.Printf("[ResolveUsernames] Resolved %d/%d usernames", len(result), len(normalizedUsernames))

	return c.JSON(fiber.Map{
		"users": result,
	})
}

// GetUserMedia returns posts with media by user
// GET /api/users/:id/media
func (h *UsersHandler) GetUserMedia(c *fiber.Ctx) error {
	id := c.Params("id")
	userID, err := uuid.Parse(id)
	if err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid user ID",
		})
	}

	// ⭐ BLOCK CHECK: Check if current user is authenticated and if there's a block
	if currentUserID, ok := c.Locals("userID").(uuid.UUID); ok {
		if h.isUserBlocked(currentUserID, userID) {
			log.Printf("🚫 [GetUserMedia] User %s is blocked from viewing media of user %s", currentUserID, userID)
			return c.Status(403).JSON(fiber.Map{
				"error":   "blocked",
				"message": "You cannot view this content",
			})
		}
	}

	// Pagination
	limit := c.QueryInt("limit", 20)
	if limit > 100 {
		limit = 100
	}

	// Get posts that have media
	var posts []models.Post
	query := h.db.DB.
		Joins("JOIN media ON media.post_id = posts.id").
		Where("posts.user_id = ? AND posts.reply_to_id IS NULL AND posts.news_id IS NULL AND posts.is_deleted = ?", userID, false).
		Preload("User").
		Preload("Media").
		Group("posts.id").
		Order("posts.is_pinned DESC, posts.created_at DESC").
		Limit(limit)

	// Optional: filter by max_id for pagination
	if maxID := c.Query("max_id"); maxID != "" {
		if id, err := uuid.Parse(maxID); err == nil {
			query = query.Where("posts.id < ?", id)
		}
	}

	if err := query.Find(&posts).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to fetch media posts",
		})
	}

	// Add engagement info for current user (if authenticated)
	currentUserID := uuid.Nil
	if uid, ok := c.Locals("userID").(uuid.UUID); ok {
		currentUserID = uid
		for i := range posts {
			var like models.Like
			err := h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&like).Error
			posts[i].IsLiked = (err == nil)

			var retweet models.Retweet
			err = h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&retweet).Error
			posts[i].IsRetweeted = (err == nil)

			var bookmark models.Bookmark
			err = h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&bookmark).Error
			posts[i].IsBookmarked = (err == nil)

			// Check post purchase
			var purchase models.PostPurchase
			err = h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&purchase).Error
			posts[i].IsPurchased = (err == nil)

			// Check subscription to author
			var subscription models.Subscription
			err = h.db.DB.Where("user_id = ? AND creator_id = ? AND status = ?", currentUserID, posts[i].UserID, "active").First(&subscription).Error
			posts[i].IsSubscriber = (err == nil)

			// Check follow status for followers-only content
			var follow models.Follow
			err = h.db.DB.Where("follower_id = ? AND following_id = ?", currentUserID, posts[i].UserID).First(&follow).Error
			posts[i].IsFollower = (err == nil)

			// Add post price if it's a paid post
			if posts[i].PriceCents > 0 {
				posts[i].PostPrice = float64(posts[i].PriceCents) / 100
			}

			// Add author subscription price
			if posts[i].User.SubscriptionPrice > 0 {
				posts[i].User.SubscriptionPriceFormatted = posts[i].User.SubscriptionPrice
			}
		}
	}

	// Convert to DTO for proper JSON serialization (camelCase)
	dtos := toPostDTOList(posts, currentUserID)

	return c.JSON(dtos)
}

// GetUserPremium returns premium/paid posts by user
// GET /api/users/:id/premium
func (h *UsersHandler) GetUserPremium(c *fiber.Ctx) error {
	id := c.Params("id")
	userID, err := uuid.Parse(id)
	if err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid user ID",
		})
	}

	// ⭐ BLOCK CHECK: Check if current user is authenticated and if there's a block
	if currentUserID, ok := c.Locals("userID").(uuid.UUID); ok {
		if h.isUserBlocked(currentUserID, userID) {
			log.Printf("🚫 [GetUserPremium] User %s is blocked from viewing premium posts of user %s", currentUserID, userID)
			return c.Status(403).JSON(fiber.Map{
				"error":   "blocked",
				"message": "You cannot view this content",
			})
		}
	}

	// Pagination
	limit := c.QueryInt("limit", 20)
	if limit > 100 {
		limit = 100
	}

	// Get premium posts (posts with price_cents > 0)
	var posts []models.Post
	query := h.db.DB.
		Where("user_id = ? AND reply_to_id IS NULL AND news_id IS NULL AND is_deleted = ? AND price_cents > ?", userID, false, 0).
		Preload("User").
		Preload("Media").
		Order("is_pinned DESC, created_at DESC").
		Limit(limit)

	// Optional: filter by max_id for pagination
	if maxID := c.Query("max_id"); maxID != "" {
		if id, err := uuid.Parse(maxID); err == nil {
			query = query.Where("id < ?", id)
		}
	}

	if err := query.Find(&posts).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to fetch premium posts",
		})
	}

	// Add engagement info for current user (if authenticated)
	currentUserID := uuid.Nil
	if uid, ok := c.Locals("userID").(uuid.UUID); ok {
		currentUserID = uid
		for i := range posts {
			var like models.Like
			err := h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&like).Error
			posts[i].IsLiked = (err == nil)

			var retweet models.Retweet
			err = h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&retweet).Error
			posts[i].IsRetweeted = (err == nil)

			var bookmark models.Bookmark
			err = h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&bookmark).Error
			posts[i].IsBookmarked = (err == nil)

			// Check post purchase
			var purchase models.PostPurchase
			err = h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&purchase).Error
			posts[i].IsPurchased = (err == nil)

			// Check subscription to author
			var subscription models.Subscription
			err = h.db.DB.Where("user_id = ? AND creator_id = ? AND status = ?", currentUserID, posts[i].UserID, "active").First(&subscription).Error
			posts[i].IsSubscriber = (err == nil)

			// Check follow status for followers-only content
			var follow models.Follow
			err = h.db.DB.Where("follower_id = ? AND following_id = ?", currentUserID, posts[i].UserID).First(&follow).Error
			posts[i].IsFollower = (err == nil)

			// Add post price if it's a paid post
			if posts[i].PriceCents > 0 {
				posts[i].PostPrice = float64(posts[i].PriceCents) / 100
			}

			// Add author subscription price
			if posts[i].User.SubscriptionPrice > 0 {
				posts[i].User.SubscriptionPriceFormatted = posts[i].User.SubscriptionPrice
			}
		}
	}

	// Convert to DTO for proper JSON serialization (camelCase)
	dtos := toPostDTOList(posts, currentUserID)

	return c.JSON(dtos)
}

// GetUserPurchased returns posts purchased by user
// GET /api/users/:id/purchased
func (h *UsersHandler) GetUserPurchased(c *fiber.Ctx) error {
	id := c.Params("id")
	userID, err := uuid.Parse(id)
	if err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid user ID",
		})
	}

	// Only allow users to view their own purchased posts
	currentUserID, ok := c.Locals("userID").(uuid.UUID)
	if !ok {
		return c.Status(401).JSON(fiber.Map{
			"error":   "unauthorized",
			"message": "Authentication required",
		})
	}

	if currentUserID != userID {
		return c.Status(403).JSON(fiber.Map{
			"error":   "forbidden",
			"message": "You can only view your own purchased posts",
		})
	}

	// Pagination
	limit := c.QueryInt("limit", 20)
	if limit > 100 {
		limit = 100
	}

	// Get purchased posts by joining post_purchases with posts
	var purchases []models.PostPurchase
	query := h.db.DB.
		Where("post_purchases.user_id = ?", userID).
		Preload("Post.User").
		Preload("Post.Media").
		Order("post_purchases.purchased_at DESC").
		Limit(limit)

	// Optional: filter by max_id for pagination
	if maxID := c.Query("max_id"); maxID != "" {
		if id, err := uuid.Parse(maxID); err == nil {
			query = query.Where("post_purchases.id < ?", id)
		}
	}

	if err := query.Find(&purchases).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to fetch purchased posts",
		})
	}

	// Extract posts from purchases and filter out deleted posts
	posts := make([]models.Post, 0, len(purchases))
	for _, purchase := range purchases {
		// Skip deleted posts
		if purchase.Post.IsDeleted {
			continue
		}
		posts = append(posts, purchase.Post)
	}

	// Add engagement info for current user
	for i := range posts {
		var like models.Like
		err := h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&like).Error
		posts[i].IsLiked = (err == nil)

		var retweet models.Retweet
		err = h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&retweet).Error
		posts[i].IsRetweeted = (err == nil)

		var bookmark models.Bookmark
		err = h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&bookmark).Error
		posts[i].IsBookmarked = (err == nil)

		// Check post purchase (should always be true since we queried purchased posts)
		var purchase models.PostPurchase
		err = h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&purchase).Error
		posts[i].IsPurchased = (err == nil)

		// Check subscription to author
		var subscription models.Subscription
		err = h.db.DB.Where("user_id = ? AND creator_id = ? AND status = ?", currentUserID, posts[i].UserID, "active").First(&subscription).Error
		posts[i].IsSubscriber = (err == nil)

		// Check follow status for followers-only content
		var follow models.Follow
		err = h.db.DB.Where("follower_id = ? AND following_id = ?", currentUserID, posts[i].UserID).First(&follow).Error
		posts[i].IsFollower = (err == nil)

		// Add post price if it's a paid post
		if posts[i].PriceCents > 0 {
			posts[i].PostPrice = float64(posts[i].PriceCents) / 100
		}

		// Add author subscription price
		if posts[i].User.SubscriptionPrice > 0 {
			posts[i].User.SubscriptionPriceFormatted = posts[i].User.SubscriptionPrice
		}
	}

	// Convert to DTO for proper JSON serialization (camelCase)
	dtos := toPostDTOList(posts, currentUserID)

	return c.JSON(dtos)
}

// GetFollowers returns user's followers
// GET /api/users/:id/followers
func (h *UsersHandler) GetFollowers(c *fiber.Ctx) error {
	id := c.Params("id")
	userID, err := uuid.Parse(id)
	if err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid user ID",
		})
	}

	limit := c.QueryInt("limit", 20)
	if limit > 100 {
		limit = 100
	}

	var follows []models.Follow
	query := h.db.DB.Where("following_id = ?", userID).
		Preload("Follower").
		Order("created_at DESC").
		Limit(limit)

	if err := query.Find(&follows).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to fetch followers",
		})
	}

	// Extract users
	users := make([]models.PublicUser, len(follows))
	for i, follow := range follows {
		users[i] = follow.Follower.ToPublic()
	}

	return c.JSON(users)
}

// GetFollowing returns users that user follows
// GET /api/users/:id/following
func (h *UsersHandler) GetFollowing(c *fiber.Ctx) error {
	id := c.Params("id")
	userID, err := uuid.Parse(id)
	if err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid user ID",
		})
	}

	limit := c.QueryInt("limit", 20)
	if limit > 100 {
		limit = 100
	}

	var follows []models.Follow
	query := h.db.DB.Where("follower_id = ?", userID).
		Preload("Following").
		Order("created_at DESC").
		Limit(limit)

	if err := query.Find(&follows).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to fetch following",
		})
	}

	// Extract users
	users := make([]models.PublicUser, len(follows))
	for i, follow := range follows {
		users[i] = follow.Following.ToPublic()
	}

	return c.JSON(users)
}

// FollowUser creates a follow relationship
// POST /api/users/:id/follow
func (h *UsersHandler) FollowUser(c *fiber.Ctx) error {
	currentUserID, err := middleware.GetUserID(c)
	if err != nil {
		return err
	}

	id := c.Params("id")
	
	var targetUserID uuid.UUID
	var targetUser models.User
	
	// Try parse as UUID first
	if parsedUUID, err := uuid.Parse(id); err == nil {
		// It's a UUID - look up user by ID
		targetUserID = parsedUUID
		if err := h.db.DB.First(&targetUser, "id = ?", targetUserID).Error; err != nil {
			return c.Status(404).JSON(fiber.Map{
				"error": "User not found",
			})
		}
	} else {
		// Not a UUID - treat as username (remove @ if present)
		username := strings.TrimPrefix(id, "@")
		if err := h.db.DB.Where("username = ?", username).First(&targetUser).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return c.Status(404).JSON(fiber.Map{
					"error": "User not found",
				})
			}
			return c.Status(500).JSON(fiber.Map{
				"error": "Database error",
			})
		}
		targetUserID = targetUser.ID
	}

	// Can't follow yourself
	if currentUserID == targetUserID {
		return c.Status(400).JSON(fiber.Map{
			"error": "Cannot follow yourself",
		})
	}

	// Check if already following
	var existingFollow models.Follow
	if err := h.db.DB.Where("follower_id = ? AND following_id = ?", currentUserID, targetUserID).
		First(&existingFollow).Error; err == nil {
		return c.Status(409).JSON(fiber.Map{
			"error": "Already following this user",
		})
	}

	// Create follow
	follow := models.Follow{
		FollowerID:  currentUserID,
		FollowingID: targetUserID,
	}

	if err := h.db.DB.Create(&follow).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to follow user",
		})
	}

	// Update counts
	h.db.DB.Model(&models.User{}).Where("id = ?", currentUserID).
		UpdateColumn("following_count", gorm.Expr("following_count + 1"))

	h.db.DB.Model(&models.User{}).Where("id = ?", targetUserID).
		UpdateColumn("followers_count", gorm.Expr("followers_count + 1"))

	// Create notification with WebSocket push
	_, err = h.notificationService.CreateNotification(services.CreateNotificationParams{
		UserID:     targetUserID,
		FromUserID: &currentUserID,
		Type:       "follow",
		PostID:     nil,
	})
	if err != nil {
		log.Printf("[FollowUser] Warning: Failed to create follow notification: %v", err)
	}

	return c.JSON(fiber.Map{
		"message": "Successfully followed user",
	})
}

// UnfollowUser removes follow relationship
// DELETE /api/users/:id/follow
func (h *UsersHandler) UnfollowUser(c *fiber.Ctx) error {
	currentUserID, err := middleware.GetUserID(c)
	if err != nil {
		return err
	}

	id := c.Params("id")
	
	var targetUserID uuid.UUID
	
	// Try parse as UUID first
	if parsedUUID, err := uuid.Parse(id); err == nil {
		// It's a UUID
		targetUserID = parsedUUID
	} else {
		// Not a UUID - treat as username (remove @ if present)
		username := strings.TrimPrefix(id, "@")
		var user models.User
		if err := h.db.DB.Where("username = ?", username).First(&user).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return c.Status(404).JSON(fiber.Map{
					"error": "User not found",
				})
			}
			return c.Status(500).JSON(fiber.Map{
				"error": "Database error",
			})
		}
		targetUserID = user.ID
	}

	// Delete follow
	result := h.db.DB.Where("follower_id = ? AND following_id = ?", currentUserID, targetUserID).
		Delete(&models.Follow{})

	if result.Error != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to unfollow user",
		})
	}

	if result.RowsAffected == 0 {
		return c.Status(404).JSON(fiber.Map{
			"error": "Not following this user",
		})
	}

	// Update counts
	h.db.DB.Model(&models.User{}).Where("id = ?", currentUserID).
		UpdateColumn("following_count", gorm.Expr("following_count - 1"))

	h.db.DB.Model(&models.User{}).Where("id = ?", targetUserID).
		UpdateColumn("followers_count", gorm.Expr("followers_count - 1"))

	// Delete follow notification (if it exists)
	if err := h.notificationService.DeleteNotification(currentUserID, targetUserID, "follow", nil); err != nil {
		log.Printf("[UnfollowUser] Warning: Failed to delete follow notification: %v", err)
	}

	return c.JSON(fiber.Map{
		"message": "Successfully unfollowed user",
	})
}

// SearchUsers searches for users by username or display name
// GET /api/search/users?q=query&limit=10
func (h *UsersHandler) SearchUsers(c *fiber.Ctx) error {
	query := c.Query("q", "")
	if query == "" {
		return c.JSON([]models.PublicUser{})
	}

	limit := c.QueryInt("limit", 10)
	if limit > 50 {
		limit = 50
	}

	var users []models.User
	searchPattern := "%" + query + "%"

	if err := h.db.DB.Where("LOWER(username) LIKE LOWER(?) OR LOWER(display_name) LIKE LOWER(?)",
		searchPattern, searchPattern).
		Limit(limit).
		Find(&users).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to search users",
		})
	}

	// Convert to public users
	publicUsers := make([]models.PublicUser, len(users))
	for i, user := range users {
		publicUsers[i] = user.ToPublic()
	}

	return c.JSON(publicUsers)
}

// GetVerificationStatus returns verification status for a user (for marketplace backend)
// GET /api/users/:id/verification-status
func (h *UsersHandler) GetVerificationStatus(c *fiber.Ctx) error {
	id := c.Params("id")
	userID, err := uuid.Parse(id)
	if err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid user ID",
		})
	}

	var user models.User
	if err := h.db.DB.Select("is_verified_seller", "verification_status").
		First(&user, "id = ?", userID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(404).JSON(fiber.Map{
				"error": "User not found",
			})
		}
		return c.Status(500).JSON(fiber.Map{
			"error": "Database error",
		})
	}

	return c.JSON(fiber.Map{
		"is_verified_seller":  user.IsVerifiedSeller,
		"verification_status": user.VerificationStatus,
	})
}

// GetUserLikes returns posts liked by user
// GET /api/users/:id/likes
func (h *UsersHandler) GetUserLikes(c *fiber.Ctx) error {
	id := c.Params("id")
	userID, err := uuid.Parse(id)
	if err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid user ID",
		})
	}

	// Pagination
	limit := c.QueryInt("limit", 20)
	if limit > 100 {
		limit = 100
	}

	// Get likes with post data
	var likes []models.Like
	query := h.db.DB.
		Where("user_id = ?", userID).
		Preload("Post.User").
		Preload("Post.Media").
		Order("created_at DESC").
		Limit(limit)

	// Optional: filter by max_id for pagination
	if maxID := c.Query("max_id"); maxID != "" {
		if id, err := uuid.Parse(maxID); err == nil {
			query = query.Where("id < ?", id)
		}
	}

	if err := query.Find(&likes).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to fetch likes",
		})
	}

	// Extract posts from likes and filter out deleted posts
	posts := make([]models.Post, 0, len(likes))
	for _, like := range likes {
		// Skip deleted posts - THIS IS THE CRITICAL FIX
		if like.Post.IsDeleted {
			continue
		}
		posts = append(posts, like.Post)
	}

	// Add engagement info for current user (if authenticated)
	currentUserID := uuid.Nil
	if uid, ok := c.Locals("userID").(uuid.UUID); ok {
		currentUserID = uid
		for i := range posts {
			var userLike models.Like
			err := h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&userLike).Error
			posts[i].IsLiked = (err == nil)

			var retweet models.Retweet
			err = h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&retweet).Error
			posts[i].IsRetweeted = (err == nil)

			var bookmark models.Bookmark
			err = h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&bookmark).Error
			posts[i].IsBookmarked = (err == nil)

			// Check post purchase
			var purchase models.PostPurchase
			err = h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&purchase).Error
			posts[i].IsPurchased = (err == nil)

			// Check subscription to author
			var subscription models.Subscription
			err = h.db.DB.Where("user_id = ? AND creator_id = ? AND status = ?", currentUserID, posts[i].UserID, "active").First(&subscription).Error
			posts[i].IsSubscriber = (err == nil)

			// Check follow status for followers-only content
			var follow models.Follow
			err = h.db.DB.Where("follower_id = ? AND following_id = ?", currentUserID, posts[i].UserID).First(&follow).Error
			posts[i].IsFollower = (err == nil)

			// Add post price if it's a paid post
			if posts[i].PriceCents > 0 {
				posts[i].PostPrice = float64(posts[i].PriceCents) / 100
			}

			// Add author subscription price
			if posts[i].User.SubscriptionPrice > 0 {
				posts[i].User.SubscriptionPriceFormatted = posts[i].User.SubscriptionPrice
			}
		}
	}

	// Convert to DTO for proper JSON serialization (camelCase)
	dtos := toPostDTOList(posts, currentUserID)

	return c.JSON(dtos)
}

// GetUserRetweets returns posts retweeted by user
// GET /api/users/:id/retweets
func (h *UsersHandler) GetUserRetweets(c *fiber.Ctx) error {
	id := c.Params("id")
	userID, err := uuid.Parse(id)
	if err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid user ID",
		})
	}

	// Pagination
	limit := c.QueryInt("limit", 20)
	if limit > 100 {
		limit = 100
	}

	// Get retweets with post data
	var retweets []models.Retweet
	query := h.db.DB.
		Where("user_id = ?", userID).
		Preload("Post.User").
		Preload("Post.Media").
		Order("created_at DESC").
		Limit(limit)

	// Optional: filter by max_id for pagination
	if maxID := c.Query("max_id"); maxID != "" {
		if id, err := uuid.Parse(maxID); err == nil {
			query = query.Where("id < ?", id)
		}
	}

	if err := query.Find(&retweets).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to fetch retweets",
		})
	}

	// Extract posts from retweets
	posts := make([]models.Post, 0, len(retweets))
	for _, retweet := range retweets {
		// Skip deleted posts
		if retweet.Post.IsDeleted {
			continue
		}
		posts = append(posts, retweet.Post)
	}

	// Add engagement info for current user (if authenticated)
	currentUserID := uuid.Nil
	if uid, ok := c.Locals("userID").(uuid.UUID); ok {
		currentUserID = uid
		for i := range posts {
			var like models.Like
			err := h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&like).Error
			posts[i].IsLiked = (err == nil)

			var retweet models.Retweet
			err = h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&retweet).Error
			posts[i].IsRetweeted = (err == nil)

			var bookmark models.Bookmark
			err = h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&bookmark).Error
			posts[i].IsBookmarked = (err == nil)

			// Check post purchase
			var purchase models.PostPurchase
			err = h.db.DB.Where("user_id = ? AND post_id = ?", currentUserID, posts[i].ID).First(&purchase).Error
			posts[i].IsPurchased = (err == nil)

			// Check subscription to author
			var subscription models.Subscription
			err = h.db.DB.Where("user_id = ? AND creator_id = ? AND status = ?", currentUserID, posts[i].UserID, "active").First(&subscription).Error
			posts[i].IsSubscriber = (err == nil)

			// Check follow status for followers-only content
			var follow models.Follow
			err = h.db.DB.Where("follower_id = ? AND following_id = ?", currentUserID, posts[i].UserID).First(&follow).Error
			posts[i].IsFollower = (err == nil)

			// Add post price if it's a paid post
			if posts[i].PriceCents > 0 {
				posts[i].PostPrice = float64(posts[i].PriceCents) / 100
			}

			// Add author subscription price
			if posts[i].User.SubscriptionPrice > 0 {
				posts[i].User.SubscriptionPriceFormatted = posts[i].User.SubscriptionPrice
			}
		}
	}

	// Конвертируем в DTO для правильной JSON сериализации (camelCase)
	dtos := toPostDTOList(posts, currentUserID)

	return c.JSON(dtos)
}
