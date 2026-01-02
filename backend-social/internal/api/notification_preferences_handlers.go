package api

import (
	"custom-backend/internal/database"
	"errors"
	"log"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type NotificationPreferencesHandler struct {
	db *database.Database
}

func NewNotificationPreferencesHandler(db *database.Database) *NotificationPreferencesHandler {
	return &NotificationPreferencesHandler{
		db: db,
	}
}

// NotificationPreferences представляет настройки уведомлений пользователя
// Primary key is user_id (no auto-increment ID)
type NotificationPreferences struct {
	UserID                    uuid.UUID `json:"user_id" gorm:"primaryKey;type:uuid"`
	NewFollowers              bool      `json:"new_followers" gorm:"default:true"`
	Mentions                  bool      `json:"mentions" gorm:"default:true"`
	Replies                   bool      `json:"replies" gorm:"default:true"`
	Reposts                   bool      `json:"reposts" gorm:"default:true"`
	Likes                     bool      `json:"likes" gorm:"default:true"`
	NewPostsFromFollowing     bool      `json:"new_posts_from_following" gorm:"default:false"`
	PostRecommendations       bool      `json:"post_recommendations" gorm:"default:true"`
	AccountUpdates            bool      `json:"account_updates" gorm:"default:true"`
	SecurityAlerts            bool      `json:"security_alerts" gorm:"default:true"`
	ProductUpdates            bool      `json:"product_updates" gorm:"default:false"`
	PaymentReceived           bool      `json:"payment_received" gorm:"default:true"`
	SubscriptionRenewal       bool      `json:"subscription_renewal" gorm:"default:true"`
	PayoutCompleted           bool      `json:"payout_completed" gorm:"default:true"`
	EmailNotificationsEnabled bool      `json:"email_notifications_enabled"`
}

// getDefaultPreferences returns default notification preferences for a new user
// This ensures the API never crashes and always returns valid data
func getDefaultPreferences(userID uuid.UUID, emailEnabled bool) NotificationPreferences {
	return NotificationPreferences{
		UserID:                    userID,
		EmailNotificationsEnabled: emailEnabled,
		// Social notifications - enabled by default
		NewFollowers:          true,
		Mentions:              true,
		Replies:               true,
		Reposts:               true,
		Likes:                 true,
		// Content notifications
		NewPostsFromFollowing: false, // Can be noisy
		PostRecommendations:   true,
		// System notifications
		AccountUpdates: true,
		SecurityAlerts: true,
		ProductUpdates: false,
		// Financial notifications
		PaymentReceived:     true,
		SubscriptionRenewal: true,
		PayoutCompleted:     true,
	}
}

// GetNotificationPreferences возвращает настройки уведомлений текущего пользователя
// GET /api/notification-preferences
func (h *NotificationPreferencesHandler) GetNotificationPreferences(c *fiber.Ctx) error {
	log.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	log.Println("[NotifPrefs] 🔔 GetNotificationPreferences called")
	log.Printf("[NotifPrefs] Request Path: %s", c.Path())
	log.Printf("[NotifPrefs] Request Method: %s", c.Method())
	
	// Debug: log all locals
	log.Printf("[NotifPrefs] Context Locals: %+v", c.Locals("userID"))

	userIDVal := c.Locals("userID")
	log.Printf("[NotifPrefs] userIDVal from context: %v (type: %T)", userIDVal, userIDVal)

	if userIDVal == nil {
		log.Println("[NotifPrefs] ❌ ERROR: userID is nil - JWT middleware may not have run")
		log.Printf("[NotifPrefs] Auth Header: %s", c.Get("Authorization"))
		log.Printf("[NotifPrefs] Cookie: %s", c.Cookies("access_token"))
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error":   "Unauthorized",
			"message": "User ID not found in context. Please ensure you are logged in.",
		})
	}

	userID, ok := userIDVal.(uuid.UUID)
	if !ok {
		log.Printf("[NotifPrefs] ❌ ERROR: Failed to convert userID to uuid.UUID, got type: %T, value: %v", userIDVal, userIDVal)
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error":   "Invalid user ID format",
			"message": "User ID in context is not a valid UUID",
		})
	}

	log.Printf("[NotifPrefs] ✅ User ID extracted: %s", userID.String())

	var prefs NotificationPreferences
	var emailNotifications bool

	// ===== FIX BUG #1: Handle user not found → 401 instead of 500 =====
	log.Println("[NotifPrefs] Fetching email_notifications_enabled from users table...")
	err := h.db.DB.Raw(`
		SELECT COALESCE(email_notifications_enabled, true) 
		FROM users 
		WHERE id = ?
	`, userID).Scan(&emailNotifications).Error

	if err != nil {
		// Check if user doesn't exist in database
		if errors.Is(err, gorm.ErrRecordNotFound) {
			log.Printf("[NotifPrefs] ❌ User not found in DB (ID: %s)", userID)
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"error":   "User not found",
				"message": "Your user account no longer exists. Please login again.",
			})
		}
		// Real database error (connection, syntax, etc.)
		log.Printf("[NotifPrefs] ❌ DB error fetching from users: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Database error occurred",
		})
	}

	log.Printf("[NotifPrefs] ✅ email_notifications_enabled: %v", emailNotifications)

	// ===== FIX BUG #2: Use RowsAffected instead of ErrRecordNotFound =====
	// Raw().Scan() does NOT return gorm.ErrRecordNotFound
	// Must check RowsAffected to detect "no rows found"
	log.Println("[NotifPrefs] Fetching from user_notification_preferences table...")
	result := h.db.DB.Raw(`
		SELECT 
			user_id, new_followers, mentions, replies, reposts, likes,
			new_posts_from_following, post_recommendations, account_updates,
			security_alerts, product_updates, payment_received, 
			subscription_renewal, payout_completed
		FROM user_notification_preferences
		WHERE user_id = ?
	`, userID).Scan(&prefs)

	// Check for REAL database errors (connection, syntax, table not found, etc.)
	if result.Error != nil {
		log.Printf("[NotifPrefs] ❌ DB error querying preferences: %v", result.Error)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Database error occurred",
		})
	}

	// Check if no row was found (new user without preferences)
	if result.RowsAffected == 0 {
		log.Println("[NotifPrefs] ⚠️  No preferences found for user (RowsAffected=0), creating defaults...")
		
		// Try to create default preferences in DB
		insertResult := h.db.DB.Exec(`
			INSERT INTO user_notification_preferences (user_id)
			VALUES (?)
			ON CONFLICT (user_id) DO NOTHING
		`, userID)

		if insertResult.Error != nil {
			// Cannot insert - return in-memory defaults
			log.Printf("[NotifPrefs] ⚠️  Cannot create in DB: %v", insertResult.Error)
			log.Println("[NotifPrefs] ✅ Returning in-memory defaults to avoid crash")
			return c.JSON(getDefaultPreferences(userID, emailNotifications))
		}

		log.Printf("[NotifPrefs] ✅ Default preferences created (affected: %d), fetching from DB...", insertResult.RowsAffected)
		
		// Fetch the newly created record
		fetchResult := h.db.DB.Raw(`
			SELECT 
				user_id, new_followers, mentions, replies, reposts, likes,
				new_posts_from_following, post_recommendations, account_updates,
				security_alerts, product_updates, payment_received, 
				subscription_renewal, payout_completed
			FROM user_notification_preferences
			WHERE user_id = ?
		`, userID).Scan(&prefs)

		if fetchResult.Error != nil || fetchResult.RowsAffected == 0 {
			// Still can't fetch after create - return defaults
			log.Printf("[NotifPrefs] ⚠️  Cannot fetch after create (err=%v, rows=%d)", fetchResult.Error, fetchResult.RowsAffected)
			log.Println("[NotifPrefs] ✅ Returning in-memory defaults")
			return c.JSON(getDefaultPreferences(userID, emailNotifications))
		}
		
		log.Println("[NotifPrefs] ✅ Successfully fetched newly created preferences")
	}

	// Set final fields
	prefs.EmailNotificationsEnabled = emailNotifications
	prefs.UserID = userID

	log.Printf("[NotifPrefs] ✅ SUCCESS - Returning preferences for user %s", userID.String())
	return c.JSON(prefs)
}

// UpdateNotificationPreferences обновляет настройки уведомлений
// PUT /api/notification-preferences
func (h *NotificationPreferencesHandler) UpdateNotificationPreferences(c *fiber.Ctx) error {
	userIDVal := c.Locals("userID")
	if userIDVal == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	userID, ok := userIDVal.(uuid.UUID)
	if !ok {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid user ID",
		})
	}

	var req NotificationPreferences
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Начинаем транзакцию
	tx := h.db.DB.Begin()
	if tx.Error != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to start transaction",
		})
	}
	defer tx.Rollback()

	// Обновляем email_notifications_enabled в таблице users
	err := tx.Exec(`
		UPDATE users 
		SET email_notifications_enabled = ?
		WHERE id = ?
	`, req.EmailNotificationsEnabled, userID).Error

	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to update email notifications",
		})
	}

	// UPSERT: вставляем или обновляем настройки в user_notification_preferences
	result := tx.Exec(`
		INSERT INTO user_notification_preferences (
			user_id, new_followers, mentions, replies, reposts, likes,
			new_posts_from_following, post_recommendations, account_updates,
			security_alerts, product_updates, payment_received,
			subscription_renewal, payout_completed
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (user_id) DO UPDATE SET
			new_followers = EXCLUDED.new_followers,
			mentions = EXCLUDED.mentions,
			replies = EXCLUDED.replies,
			reposts = EXCLUDED.reposts,
			likes = EXCLUDED.likes,
			new_posts_from_following = EXCLUDED.new_posts_from_following,
			post_recommendations = EXCLUDED.post_recommendations,
			account_updates = EXCLUDED.account_updates,
			security_alerts = EXCLUDED.security_alerts,
			product_updates = EXCLUDED.product_updates,
			payment_received = EXCLUDED.payment_received,
			subscription_renewal = EXCLUDED.subscription_renewal,
			payout_completed = EXCLUDED.payout_completed
	`,
		userID,
		req.NewFollowers,
		req.Mentions,
		req.Replies,
		req.Reposts,
		req.Likes,
		req.NewPostsFromFollowing,
		req.PostRecommendations,
		req.AccountUpdates,
		req.SecurityAlerts,
		req.ProductUpdates,
		req.PaymentReceived,
		req.SubscriptionRenewal,
		req.PayoutCompleted,
	)

	if result.Error != nil {
		log.Printf("[NotifPrefs] UPDATE error: %v", result.Error)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to update notification preferences",
		})
	}

	log.Printf("[NotifPrefs] UPDATE affected rows: %d", result.RowsAffected)

	// Коммитим транзакцию
	if err := tx.Commit().Error; err != nil {
		log.Printf("[NotifPrefs] COMMIT error: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to commit transaction",
		})
	}

	log.Println("[NotifPrefs] Transaction committed successfully")

	// Возвращаем обновленные настройки (важно: после коммита!)
	return h.GetNotificationPreferences(c)
}
