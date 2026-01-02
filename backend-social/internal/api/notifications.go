package api

import (
	"fmt"
	"time"

	"custom-backend/internal/database"
	"custom-backend/internal/models"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

type NotificationsHandler struct {
	db *database.Database
}

func NewNotificationsHandler(db *database.Database) *NotificationsHandler {
	return &NotificationsHandler{
		db: db,
	}
}

// GetNotifications возвращает уведомления пользователя
// GET /api/notifications?limit=20&offset=0&unread_only=false
func (h *NotificationsHandler) GetNotifications(c *fiber.Ctx) error {
	// 🔍 DEBUG: Log request start
	fmt.Printf("\n========== [GetNotifications] REQUEST START ==========\n")
	
	userIDInterface := c.Locals("userID")
	userID, ok := userIDInterface.(uuid.UUID)
	if !ok {
		// Пытаемся преобразовать из строки
		userIDStr, strOk := userIDInterface.(string)
		if !strOk {
			fmt.Printf("❌ [GetNotifications] Invalid user ID format: %T\n", userIDInterface)
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Invalid user ID format",
			})
		}
		var err error
		userID, err = uuid.Parse(userIDStr)
		if err != nil {
			fmt.Printf("❌ [GetNotifications] Failed to parse user ID: %v\n", err)
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Invalid user ID",
			})
		}
	}
	
	fmt.Printf("✅ [GetNotifications] User ID: %s\n", userID.String())

	// Параметры пагинации
	limit := c.QueryInt("limit", 20)
	offset := c.QueryInt("offset", 0)
	if limit > 100 {
		limit = 100
	}

	// Фильтр только непрочитанных
	unreadOnly := c.QueryBool("unread_only", false)
	
	fmt.Printf("📋 [GetNotifications] Params: limit=%d, offset=%d, unreadOnly=%v\n", limit, offset, unreadOnly)

	// Базовый запрос
	query := h.db.DB.Model(&models.Notification{}).
		Where("user_id = ?", userID).
		Preload("FromUser").
		Preload("Post.User")

	// Фильтр по статусу
	if unreadOnly {
		query = query.Where("read = ?", false)
	}

	// 🔧 ФИЛЬТРАЦИЯ ПО НАСТРОЙКАМ ПОЛЬЗОВАТЕЛЯ
	// Получаем настройки уведомлений
	var preferences struct {
		NewFollowers bool `gorm:"column:new_followers"`
		Mentions     bool `gorm:"column:mentions"`
		Replies      bool `gorm:"column:replies"`
		Reposts      bool `gorm:"column:reposts"`
		Likes        bool `gorm:"column:likes"`
	}
	
	err := h.db.DB.Raw(`
		SELECT 
			COALESCE(new_followers, true) as new_followers,
			COALESCE(mentions, true) as mentions,
			COALESCE(replies, true) as replies,
			COALESCE(reposts, true) as reposts,
			COALESCE(likes, true) as likes
		FROM user_notification_preferences
		WHERE user_id = ?
	`, userID).Scan(&preferences).Error
	
	// Если настроек нет (новый пользователь), используем значения по умолчанию (все true)
	if err != nil || h.db.DB.RowsAffected == 0 {
		fmt.Printf("⚠️  [GetNotifications] No preferences found, using defaults (all enabled)\n")
		preferences.NewFollowers = true
		preferences.Mentions = true
		preferences.Replies = true
		preferences.Reposts = true
		preferences.Likes = true
	}
	
	fmt.Printf("⚙️  [GetNotifications] User preferences loaded:\n")
	fmt.Printf("  - new_followers: %v\n", preferences.NewFollowers)
	fmt.Printf("  - mentions: %v\n", preferences.Mentions)
	fmt.Printf("  - replies: %v\n", preferences.Replies)
	fmt.Printf("  - reposts: %v\n", preferences.Reposts)
	fmt.Printf("  - likes: %v\n", preferences.Likes)
	
	// Собираем разрешенные типы уведомлений
	var allowedTypes []string
	if preferences.NewFollowers {
		allowedTypes = append(allowedTypes, "follow", "unfollow")
	}
	if preferences.Mentions {
		allowedTypes = append(allowedTypes, "mention")
	}
	if preferences.Replies {
		allowedTypes = append(allowedTypes, "reply")
	}
	if preferences.Reposts {
		allowedTypes = append(allowedTypes, "retweet")
	}
	if preferences.Likes {
		allowedTypes = append(allowedTypes, "like", "comment_like")
	}
	
	// Если все типы отключены, возвращаем пустой список
	if len(allowedTypes) == 0 {
		fmt.Printf("🚫 [GetNotifications] All notification types disabled by user preferences\n")
		return c.JSON(fiber.Map{
			"notifications": []interface{}{},
			"total":         0,
			"unread_count":  0,
			"limit":         limit,
			"offset":        offset,
		})
	}
	
	// Применяем фильтр по типам
	query = query.Where("type IN ?", allowedTypes)
	fmt.Printf("✅ [GetNotifications] Filtering by allowed types: %v\n", allowedTypes)

	// Получаем уведомления
	var notifications []models.Notification
	var total int64

	query.Count(&total)
	fmt.Printf("📊 [GetNotifications] Total notifications in DB (after preferences filter): %d\n", total)

	if err := query.
		Order("created_at DESC").
		Limit(limit).
		Offset(offset).
		Find(&notifications).Error; err != nil {
		fmt.Printf("❌ [GetNotifications] DB query error: %v\n", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch notifications",
		})
	}
	
	fmt.Printf("✅ [GetNotifications] Fetched %d notifications from DB\n", len(notifications))

	// Считаем непрочитанные
	var unreadCount int64
	h.db.DB.Model(&models.Notification{}).
		Where("user_id = ? AND read = ?", userID, false).
		Count(&unreadCount)
	
	fmt.Printf("📬 [GetNotifications] Unread count: %d\n", unreadCount)

	// Конвертируем для правильного JSON вывода
	type NotificationResponse struct {
		ID         string       `json:"id"`
		UserID     string       `json:"user_id"`
		FromUserID *string      `json:"from_user_id,omitempty"`
		Type       string       `json:"type"`
		PostID     *string      `json:"post_id,omitempty"`
		IsRead     bool         `json:"is_read"`
		CreatedAt  time.Time    `json:"created_at"`
		FromUser   *models.User `json:"from_user,omitempty"`
		Post       *models.Post `json:"post,omitempty"`
	}

	var responseNotifications []NotificationResponse
	for i, n := range notifications {
		fmt.Printf("\n--- [GetNotifications] Processing notification #%d ---\n", i+1)
		fmt.Printf("  ID: %s\n", n.ID.String())
		fmt.Printf("  Type: %s\n", n.Type)
		fmt.Printf("  Read: %v\n", n.Read)
		fmt.Printf("  FromUser loaded: %v\n", n.FromUser != nil)
		if n.FromUser != nil {
			fmt.Printf("  FromUser.Username: %s\n", n.FromUser.Username)
			fmt.Printf("  FromUser.DisplayName: %s\n", n.FromUser.DisplayName)
		}
		fmt.Printf("  Post loaded: %v\n", n.Post != nil)
		if n.Post != nil {
			fmt.Printf("  Post.ID: %s\n", n.Post.ID.String())
			fmt.Printf("  Post.Content: %.50s...\n", n.Post.Content)
		}
		
		resp := NotificationResponse{
			ID:        n.ID.String(),
			UserID:    n.UserID.String(),
			Type:      n.Type,
			IsRead:    n.Read,
			CreatedAt: n.CreatedAt,
			FromUser:  n.FromUser,
			Post:      n.Post,
		}

		if n.FromUserID != nil {
			fromUserID := n.FromUserID.String()
			resp.FromUserID = &fromUserID
		}

		if n.PostID != nil {
			postID := n.PostID.String()
			resp.PostID = &postID
		}

		responseNotifications = append(responseNotifications, resp)
	}
	
	fmt.Printf("\n✅ [GetNotifications] Converted %d notifications to response format\n", len(responseNotifications))

	fmt.Printf("📤 [GetNotifications] Sending response with %d notifications\n", len(responseNotifications))
	fmt.Printf("========== [GetNotifications] REQUEST END ==========\n\n")
	
	return c.JSON(fiber.Map{
		"notifications": responseNotifications,
		"total":         total,
		"unread_count":  unreadCount,
		"limit":         limit,
		"offset":        offset,
	})
}

// MarkAsRead помечает уведомление как прочитанное
// PATCH /api/notifications/:id/read
func (h *NotificationsHandler) MarkAsRead(c *fiber.Ctx) error {
	userID := c.Locals("userID").(uuid.UUID)
	notificationID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid notification ID",
		})
	}

	// Обновляем уведомление
	result := h.db.DB.Model(&models.Notification{}).
		Where("id = ? AND user_id = ?", notificationID, userID).
		Update("read", true)

	if result.Error != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to mark notification as read",
		})
	}

	if result.RowsAffected == 0 {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Notification not found",
		})
	}

	return c.JSON(fiber.Map{
		"message": "Notification marked as read",
	})
}

// MarkAllAsRead помечает все уведомления как прочитанные
// PATCH /api/notifications/read-all
func (h *NotificationsHandler) MarkAllAsRead(c *fiber.Ctx) error {
	userID := c.Locals("userID").(uuid.UUID)

	// Обновляем все уведомления пользователя
	result := h.db.DB.Model(&models.Notification{}).
		Where("user_id = ? AND read = ?", userID, false).
		Update("read", true)

	if result.Error != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to mark notifications as read",
		})
	}

	return c.JSON(fiber.Map{
		"message":       "All notifications marked as read",
		"updated_count": result.RowsAffected,
	})
}

// DeleteNotification удаляет уведомление
// DELETE /api/notifications/:id
func (h *NotificationsHandler) DeleteNotification(c *fiber.Ctx) error {
	userID := c.Locals("userID").(uuid.UUID)
	notificationID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid notification ID",
		})
	}

	// Удаляем уведомление
	result := h.db.DB.
		Where("id = ? AND user_id = ?", notificationID, userID).
		Delete(&models.Notification{})

	if result.Error != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to delete notification",
		})
	}

	if result.RowsAffected == 0 {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Notification not found",
		})
	}

	return c.JSON(fiber.Map{
		"message": "Notification deleted",
	})
}

// GetUnreadCount возвращает количество непрочитанных уведомлений
// GET /api/notifications/unread-count
func (h *NotificationsHandler) GetUnreadCount(c *fiber.Ctx) error {
	userIDInterface := c.Locals("userID")
	userID, ok := userIDInterface.(uuid.UUID)
	if !ok {
		// Пытаемся преобразовать из строки
		userIDStr, strOk := userIDInterface.(string)
		if !strOk {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Invalid user ID format",
			})
		}
		var err error
		userID, err = uuid.Parse(userIDStr)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Invalid user ID",
			})
		}
	}

	// 🔧 ФИЛЬТРАЦИЯ ПО НАСТРОЙКАМ ПОЛЬЗОВАТЕЛЯ (то же самое, что и в GetNotifications)
	var preferences struct {
		NewFollowers bool `gorm:"column:new_followers"`
		Mentions     bool `gorm:"column:mentions"`
		Replies      bool `gorm:"column:replies"`
		Reposts      bool `gorm:"column:reposts"`
		Likes        bool `gorm:"column:likes"`
	}
	
	err := h.db.DB.Raw(`
		SELECT 
			COALESCE(new_followers, true) as new_followers,
			COALESCE(mentions, true) as mentions,
			COALESCE(replies, true) as replies,
			COALESCE(reposts, true) as reposts,
			COALESCE(likes, true) as likes
		FROM user_notification_preferences
		WHERE user_id = ?
	`, userID).Scan(&preferences).Error
	
	// Если настроек нет, используем значения по умолчанию (все true)
	if err != nil || h.db.DB.RowsAffected == 0 {
		preferences.NewFollowers = true
		preferences.Mentions = true
		preferences.Replies = true
		preferences.Reposts = true
		preferences.Likes = true
	}
	
	// Собираем разрешенные типы уведомлений
	var allowedTypes []string
	if preferences.NewFollowers {
		allowedTypes = append(allowedTypes, "follow", "unfollow")
	}
	if preferences.Mentions {
		allowedTypes = append(allowedTypes, "mention")
	}
	if preferences.Replies {
		allowedTypes = append(allowedTypes, "reply")
	}
	if preferences.Reposts {
		allowedTypes = append(allowedTypes, "retweet")
	}
	if preferences.Likes {
		allowedTypes = append(allowedTypes, "like", "comment_like")
	}
	
	// Если все типы отключены, возвращаем 0
	if len(allowedTypes) == 0 {
		return c.JSON(fiber.Map{
			"unread_count": 0,
		})
	}

	// Считаем только непрочитанные уведомления разрешенных типов
	var count int64
	if err := h.db.DB.Model(&models.Notification{}).
		Where("user_id = ? AND read = ? AND type IN ?", userID, false, allowedTypes).
		Count(&count).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to get unread count",
		})
	}

	return c.JSON(fiber.Map{
		"unread_count": count,
	})
}
