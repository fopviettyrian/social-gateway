package api

import (
	"time"

	"custom-backend/internal/database"
	"custom-backend/internal/models"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

type WidgetsHandler struct {
	db *database.Database
}

func NewWidgetsHandler(db *database.Database) *WidgetsHandler {
	return &WidgetsHandler{
		db: db,
	}
}

// GetNewsById возвращает одну новость по ID
// GET /api/widgets/news/:id
func (h *WidgetsHandler) GetNewsById(c *fiber.Ctx) error {
	newsID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid news ID",
		})
	}

	var news models.News
	if err := h.db.DB.Where("id = ? AND is_active = ?", newsID, true).First(&news).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "News not found",
		})
	}

	return c.JSON(news)
}

// GetNews возвращает активные новости
// GET /api/widgets/news?limit=10&category=crypto
func (h *WidgetsHandler) GetNews(c *fiber.Ctx) error {
	limit := c.QueryInt("limit", 10)
	if limit > 50 {
		limit = 50
	}

	category := c.Query("category")

	query := h.db.DB.Model(&models.News{}).
		Where("is_active = ?", true).
		Order("published_at DESC").
		Limit(limit)

	if category != "" {
		query = query.Where("category = ?", category)
	}

	var news []models.News
	if err := query.Find(&news).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch news",
		})
	}

	// Если новостей нет, возвращаем пустой массив (не ошибку)
	if len(news) == 0 {
		return c.JSON([]models.News{})
	}

	return c.JSON(news)
}

// GetTrendingTickers возвращает трендовые тикеры (топ по упоминаниям)
// GET /api/widgets/trending-tickers?limit=5&timeframe=24h
func (h *WidgetsHandler) GetTrendingTickers(c *fiber.Ctx) error {
	limit := c.QueryInt("limit", 5)
	if limit > 20 {
		limit = 20
	}

	timeframe := c.Query("timeframe", "24h")

	// Вычисляем временной промежуток
	var since time.Time
	switch timeframe {
	case "6h":
		since = time.Now().Add(-6 * time.Hour)
	case "12h":
		since = time.Now().Add(-12 * time.Hour)
	case "24h":
		since = time.Now().Add(-24 * time.Hour)
	case "7d":
		since = time.Now().Add(-7 * 24 * time.Hour)
	default:
		since = time.Now().Add(-24 * time.Hour)
	}

	// 🔍 DEBUG: Log request parameters
	println("🎯 [GetTrendingTickers] Request params:", "limit=", limit, "timeframe=", timeframe, "since=", since.Format("2006-01-02 15:04:05"))

	// Агрегируем тикеры из metadata постов
	type TickerCount struct {
		Ticker string `json:"ticker"`
		Count  int64  `json:"count"`
	}

	var results []TickerCount

	// SQL запрос для подсчета упоминаний тикеров
	// ✅ FIX: Support both 'ticker' and 'symbol' fields (legacy vs new format)
	query := h.db.DB.Raw(`
		SELECT 
			COALESCE(metadata->>'ticker', metadata->>'symbol') as ticker,
			COUNT(*) as count
		FROM posts
		WHERE 
			created_at >= ?
			AND (metadata->>'ticker' IS NOT NULL OR metadata->>'symbol' IS NOT NULL)
			AND COALESCE(metadata->>'ticker', metadata->>'symbol') != ''
		GROUP BY COALESCE(metadata->>'ticker', metadata->>'symbol')
		ORDER BY count DESC
		LIMIT ?
	`, since, limit)
	
	query.Scan(&results)

	// 🔍 DEBUG: Log query results
	println("📊 [GetTrendingTickers] Results count:", len(results))
	if len(results) > 0 {
		println("📊 [GetTrendingTickers] First ticker:", results[0].Ticker, "count:", results[0].Count)
		for i, r := range results {
			println("📊 [GetTrendingTickers]", i+1, ".", r.Ticker, "=", r.Count, "mentions")
		}
	} else {
		println("⚠️ [GetTrendingTickers] No tickers found in database")
		
		// 🔍 DEBUG: Check if there are ANY posts with ticker OR symbol in metadata
		var totalPostsWithTicker int64
		h.db.DB.Raw(`
			SELECT COUNT(*) 
			FROM posts 
			WHERE (metadata->>'ticker' IS NOT NULL AND metadata->>'ticker' != '')
				OR (metadata->>'symbol' IS NOT NULL AND metadata->>'symbol' != '')
		`).Scan(&totalPostsWithTicker)
		println("🔍 [GetTrendingTickers] Total posts with ticker/symbol (any time):", totalPostsWithTicker)
		
		// 🔍 DEBUG: Check posts in timeframe (without ticker filter)
		var postsInTimeframe int64
		h.db.DB.Raw(`SELECT COUNT(*) FROM posts WHERE created_at >= ?`, since).Scan(&postsInTimeframe)
		println("🔍 [GetTrendingTickers] Total posts in timeframe:", postsInTimeframe)
	}

	// Если тикеров нет, возвращаем пустой массив (не ошибку)
	if len(results) == 0 {
		return c.JSON([]TickerCount{})
	}

	return c.JSON(results)
}

// GetTopAuthors возвращает топ авторов (по активности)
// GET /api/widgets/top-authors?limit=5&timeframe=7d
func (h *WidgetsHandler) GetTopAuthors(c *fiber.Ctx) error {
	limit := c.QueryInt("limit", 5)
	if limit > 20 {
		limit = 20
	}

	timeframe := c.Query("timeframe", "7d")

	// Get current user ID to exclude from suggestions
	var excludeUserID *uuid.UUID
	if userID := c.Locals("userID"); userID != nil {
		uid := userID.(uuid.UUID)
		excludeUserID = &uid
	}

	var since time.Time
	switch timeframe {
	case "24h":
		since = time.Now().Add(-24 * time.Hour)
	case "7d":
		since = time.Now().Add(-7 * 24 * time.Hour)
	case "30d":
		since = time.Now().Add(-30 * 24 * time.Hour)
	default:
		since = time.Now().Add(-7 * 24 * time.Hour)
	}

	type AuthorStats struct {
		UserID          uuid.UUID `json:"user_id"`
		Username        string    `json:"username"`
		DisplayName     string    `json:"display_name"`
		AvatarURL       string    `json:"avatar_url"`
		PostsCount      int64     `json:"posts_count"`
		LikesCount      int64     `json:"likes_count"`
		TotalEngagement int64     `json:"total_engagement"`
	}

	var authors []AuthorStats

	// SQL запрос для получения топ авторов (исключая текущего пользователя)
	if excludeUserID != nil {
		h.db.DB.Raw(`
			SELECT 
				u.id as user_id,
				u.username,
				u.display_name,
				u.avatar_url,
				COUNT(DISTINCT p.id) as posts_count,
				COALESCE(SUM(p.likes_count), 0) as likes_count,
				(COUNT(DISTINCT p.id) * 10 + COALESCE(SUM(p.likes_count), 0)) as total_engagement
			FROM users u
			INNER JOIN posts p ON p.user_id = u.id
			WHERE p.created_at >= ? AND u.id != ?
			GROUP BY u.id, u.username, u.display_name, u.avatar_url
			ORDER BY total_engagement DESC
			LIMIT ?
		`, since, excludeUserID, limit).Scan(&authors)
	} else {
		// If user is not authenticated, don't exclude anyone
		h.db.DB.Raw(`
			SELECT 
				u.id as user_id,
				u.username,
				u.display_name,
				u.avatar_url,
				COUNT(DISTINCT p.id) as posts_count,
				COALESCE(SUM(p.likes_count), 0) as likes_count,
				(COUNT(DISTINCT p.id) * 10 + COALESCE(SUM(p.likes_count), 0)) as total_engagement
			FROM users u
			INNER JOIN posts p ON p.user_id = u.id
			WHERE p.created_at >= ?
			GROUP BY u.id, u.username, u.display_name, u.avatar_url
			ORDER BY total_engagement DESC
			LIMIT ?
		`, since, limit).Scan(&authors)
	}

	// Если авторов нет, возвращаем пустой массив (не ошибку)
	if len(authors) == 0 {
		return c.JSON([]AuthorStats{})
	}

	return c.JSON(authors)
}

// GetMyEarnings возвращает доходы текущего пользователя
// GET /api/widgets/my-earnings?period=30d
func (h *WidgetsHandler) GetMyEarnings(c *fiber.Ctx) error {
	// userID := c.Locals("userID").(uuid.UUID)
	// period := c.Query("period", "30d")

	// Здесь должна быть логика подсчета доходов
	// Пока возвращаем mock данные
	return c.JSON(fiber.Map{
		"mrr":                  500.00,
		"total_revenue":        1500.00,
		"subscribers_count":    25,
		"posts_sold":           15,
		"avg_post_price":       10.00,
		"top_posts_by_revenue": []fiber.Map{},
	})
}

// GetMySubscriptions возвращает подписки текущего пользователя
// GET /api/widgets/my-subscriptions
func (h *WidgetsHandler) GetMySubscriptions(c *fiber.Ctx) error {
	// Получаем список подписок (здесь должна быть таблица subscriptions)
	// Пока возвращаем пустой массив
	return c.JSON([]fiber.Map{})
}

// GetMyActivity возвращает активность текущего пользователя
// GET /api/widgets/my-activity?period=7d
func (h *WidgetsHandler) GetMyActivity(c *fiber.Ctx) error {
	userID := c.Locals("userID").(uuid.UUID)
	period := c.Query("period", "7d")

	// Note: period parameter is accepted but not used for filtering
	// Widget shows total lifetime activity, not just recent period

	// Подсчитываем статистику
	var posts int64
	var likes int64
	var comments int64

	// Count ALL non-deleted posts by user (not limited by period)
	// This shows total activity, not just recent
	h.db.DB.Model(&models.Post{}).
		Where("user_id = ? AND is_deleted = ? AND deleted_at IS NULL", userID, false).
		Count(&posts)

	// Count ALL likes given by user (not limited by period)
	// Only count likes on posts that still exist (not deleted)
	h.db.DB.Table("likes").
		Joins("INNER JOIN posts ON likes.post_id = posts.id").
		Where("likes.user_id = ? AND posts.is_deleted = ? AND posts.deleted_at IS NULL", userID, false).
		Count(&likes)

	// Count ALL comments (posts with reply_to_id, excluding deleted)
	// This includes all replies/comments user has made
	h.db.DB.Model(&models.Post{}).
		Where("user_id = ? AND reply_to_id IS NOT NULL AND is_deleted = ? AND deleted_at IS NULL", userID, false).
		Count(&comments)

	return c.JSON(fiber.Map{
		"posts":    posts,
		"likes":    likes,
		"comments": comments,
		"period":   period,
	})
}

// GetExploreCollections возвращает коллекции для страницы Explore
// GET /api/widgets/explore-collections?limit=10
func (h *WidgetsHandler) GetExploreCollections(c *fiber.Ctx) error {
	limit := c.QueryInt("limit", 10)
	if limit > 50 {
		limit = 50
	}

	var collections []models.ExploreCollection
	if err := h.db.DB.Where("is_active = ?", true).
		Order("display_order ASC, created_at DESC").
		Limit(limit).
		Find(&collections).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch explore collections",
		})
	}

	// Если коллекций нет, возвращаем пустой массив
	if len(collections) == 0 {
		return c.JSON([]models.ExploreCollection{})
	}

	return c.JSON(collections)
}

// GetExploreStories возвращает истории для страницы Explore
// GET /api/widgets/explore-stories?limit=10
func (h *WidgetsHandler) GetExploreStories(c *fiber.Ctx) error {
	limit := c.QueryInt("limit", 10)
	if limit > 50 {
		limit = 50
	}

	var stories []models.ExploreStory
	if err := h.db.DB.Where("is_active = ?", true).
		Order("display_order ASC, created_at DESC").
		Limit(limit).
		Find(&stories).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch explore stories",
		})
	}

	// Если историй нет, возвращаем пустой массив
	if len(stories) == 0 {
		return c.JSON([]models.ExploreStory{})
	}

	return c.JSON(stories)
}
