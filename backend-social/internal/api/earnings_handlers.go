package api

import (
	"custom-backend/internal/database"
	"custom-backend/internal/models"
	"log"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

type EarningsHandler struct {
	db *database.Database
}

func NewEarningsHandler(db *database.Database) *EarningsHandler {
	return &EarningsHandler{
		db: db,
	}
}

type MyEarningsResponse struct {
	MRR                  float64 `json:"mrr"`                   // Monthly Recurring Revenue
	TotalRevenue         float64 `json:"total_revenue"`         // Total revenue in period
	SubscribersCount     int     `json:"subscribers_count"`     // Active subscribers
	PostsSold            int     `json:"posts_sold"`            // Posts sold in period
	AvgPostPrice         float64 `json:"avg_post_price"`        // Average post price
	TipsReceived         float64 `json:"tips_received"`         // Total tips in period
	TipsCount            int     `json:"tips_count"`            // Number of tips
	SubscriptionsRevenue float64 `json:"subscriptions_revenue"` // Revenue from subscriptions
	PostsRevenue         float64 `json:"posts_revenue"`         // Revenue from post sales
	TopPostsByRevenue    []any   `json:"top_posts_by_revenue"`  // Top earning posts
}

// GetMyEarnings returns earnings statistics for the authenticated user
func (h *EarningsHandler) GetMyEarnings(c *fiber.Ctx) error {
	log.Printf("[EARNINGS] ===== GetMyEarnings START =====")

	// Get authenticated user
	userID := c.Locals("userID")
	if userID == nil {
		log.Printf("[EARNINGS] ❌ Unauthorized access attempt")
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	userUUID := userID.(uuid.UUID)
	log.Printf("[EARNINGS] ✅ User authenticated: %v", userUUID)

	// Get period parameter (7d, 30d, 90d)
	period := c.Query("period", "30d")
	log.Printf("[EARNINGS] 📅 Period: %s", period)

	// Calculate date range
	var startDate time.Time
	switch period {
	case "7d":
		startDate = time.Now().AddDate(0, 0, -7)
	case "30d":
		startDate = time.Now().AddDate(0, 0, -30)
	case "90d":
		startDate = time.Now().AddDate(0, 0, -90)
	default:
		startDate = time.Now().AddDate(0, 0, -30)
	}
	log.Printf("[EARNINGS] 📅 Start date: %s", startDate.Format(time.RFC3339))

	response := MyEarningsResponse{
		TopPostsByRevenue: []any{},
	}

	// 1. Calculate TIPS revenue
	var tipsData struct {
		TotalCents int64
		Count      int64
	}

	err := h.db.DB.Raw(`
		SELECT 
			COALESCE(SUM(amount_cents), 0) as total_cents,
			COALESCE(COUNT(*), 0) as count
		FROM tips
		WHERE recipient_id = ?
			AND status = ?
			AND created_at >= ?
	`, userUUID, models.TipStatusSucceeded, startDate).Scan(&tipsData).Error

	if err != nil {
		log.Printf("[EARNINGS] ❌ Error calculating tips: %v", err)
	} else {
		response.TipsReceived = float64(tipsData.TotalCents) / 100.0
		response.TipsCount = int(tipsData.Count)
		log.Printf("[EARNINGS] 💰 Tips: $%.2f (%d tips)", response.TipsReceived, response.TipsCount)
	}

	// 2. Calculate POST SALES revenue
	var postsData struct {
		TotalCents int64
		Count      int64
		AvgCents   float64
	}

	err = h.db.DB.Raw(`
		SELECT 
			COALESCE(SUM(amount_cents), 0) as total_cents,
			COALESCE(COUNT(*), 0) as count,
			COALESCE(AVG(amount_cents), 0) as avg_cents
		FROM post_purchases
		WHERE post_id IN (
			SELECT id FROM posts WHERE user_id = ?
		)
		AND purchased_at >= ?
	`, userUUID, startDate).Scan(&postsData).Error

	if err != nil {
		log.Printf("[EARNINGS] ❌ Error calculating post sales: %v", err)
	} else {
		response.PostsRevenue = float64(postsData.TotalCents) / 100.0
		response.PostsSold = int(postsData.Count)
		response.AvgPostPrice = postsData.AvgCents / 100.0
		log.Printf("[EARNINGS] 📝 Posts: $%.2f (%d sold, avg $%.2f)",
			response.PostsRevenue, response.PostsSold, response.AvgPostPrice)
	}

	// 3. Calculate SUBSCRIPTIONS revenue and count
	// Note: DB column is 'user_id', not 'subscriber_id'
	var subsData struct {
		Count       int64
		TotalCents  int64
		ActiveCount int64
	}

	err = h.db.DB.Raw(`
		SELECT 
			COALESCE(COUNT(*), 0) as count,
			COALESCE(SUM(COALESCE(price_cents, 0)), 0) as total_cents,
			COALESCE(COUNT(CASE WHEN status = 'active' THEN 1 END), 0) as active_count
		FROM subscriptions
		WHERE creator_id = ?
			AND created_at >= ?
	`, userUUID, startDate).Scan(&subsData).Error

	if err != nil {
		log.Printf("[EARNINGS] ❌ Error calculating subscriptions: %v", err)
	} else {
		response.SubscriptionsRevenue = float64(subsData.TotalCents) / 100.0
		response.SubscribersCount = int(subsData.ActiveCount)
		log.Printf("[EARNINGS] 📊 Subscriptions: $%.2f (%d active subscribers)",
			response.SubscriptionsRevenue, response.SubscribersCount)
	}

	// 4. Calculate MRR (Monthly Recurring Revenue from active subscriptions)
	var mrrData struct {
		TotalCents int64
	}

	err = h.db.DB.Raw(`
		SELECT COALESCE(SUM(COALESCE(price_cents, 0)), 0) as total_cents
		FROM subscriptions
		WHERE creator_id = ?
			AND status = 'active'
	`, userUUID).Scan(&mrrData).Error

	if err != nil {
		log.Printf("[EARNINGS] ❌ Error calculating MRR: %v", err)
	} else {
		response.MRR = float64(mrrData.TotalCents) / 100.0
		log.Printf("[EARNINGS] 📈 MRR: $%.2f", response.MRR)
	}

	// 5. Calculate TOTAL revenue (tips + posts + subscriptions)
	response.TotalRevenue = response.TipsReceived + response.PostsRevenue + response.SubscriptionsRevenue
	log.Printf("[EARNINGS] 💵 Total Revenue: $%.2f", response.TotalRevenue)

	log.Printf("[EARNINGS] ===== GetMyEarnings END =====")
	log.Printf("[EARNINGS] 📊 Summary: Total=$%.2f (Tips=$%.2f, Posts=$%.2f, Subs=$%.2f), MRR=$%.2f",
		response.TotalRevenue,
		response.TipsReceived,
		response.PostsRevenue,
		response.SubscriptionsRevenue,
		response.MRR)

	return c.JSON(response)
}
