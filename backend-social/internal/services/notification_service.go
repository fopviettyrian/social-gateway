package services

import (
	"fmt"
	"log"
	"time"

	"custom-backend/internal/cache"
	"custom-backend/internal/models"
	"custom-backend/internal/websocket"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// NotificationService handles notification creation with WebSocket publishing
type NotificationService struct {
	db    *gorm.DB
	cache *cache.Cache
}

// NewNotificationService creates a new notification service
func NewNotificationService(db *gorm.DB, cache *cache.Cache) *NotificationService {
	return &NotificationService{
		db:    db,
		cache: cache,
	}
}

// CreateNotificationParams contains parameters for creating a notification
type CreateNotificationParams struct {
	UserID     uuid.UUID  // User who will receive the notification
	FromUserID *uuid.UUID // User who triggered the notification (actor)
	Type       string     // Notification type: like, reply, retweet, follow, unfollow, etc.
	PostID     *uuid.UUID // Related post ID (optional)
	Content    string     // Additional content (optional)
}

// CreateNotification creates a notification in DB and publishes to WebSocket if user is online
// Returns error only if DB save fails. WebSocket push failures are logged but don't fail the operation.
func (s *NotificationService) CreateNotification(params CreateNotificationParams) (*models.Notification, error) {
	log.Printf("\n========== [NotificationService] CreateNotification START ==========")
	log.Printf("Params: type=%s, user=%s, from=%v, post=%v", params.Type, params.UserID, params.FromUserID, params.PostID)
	
	// Validate: Don't create self-notifications
	if params.FromUserID != nil && *params.FromUserID == params.UserID {
		log.Printf("[NotificationService] ❌ Skipping self-notification for user %s", params.UserID)
		log.Printf("========================================================\n")
		return nil, nil
	}

	// Create notification record
	notification := models.Notification{
		ID:         uuid.New(),
		UserID:     params.UserID,
		FromUserID: params.FromUserID,
		Type:       params.Type,
		PostID:     params.PostID,
		Read:       false,
		CreatedAt:  time.Now(),
	}

	log.Printf("[NotificationService] 💾 Saving notification to DB: id=%s", notification.ID)
	
	// Save to database
	if err := s.db.Create(&notification).Error; err != nil {
		log.Printf("[NotificationService] ❌ DB Create failed: %v", err)
		log.Printf("========================================================\n")
		return nil, fmt.Errorf("failed to create notification in DB: %w", err)
	}

	log.Printf("[NotificationService] ✅ Notification saved to DB successfully")

	// Preload relations for complete notification data
	log.Printf("[NotificationService] 🔄 Preloading FromUser and Post relations...")
	if err := s.db.Preload("FromUser").Preload("Post").First(&notification, notification.ID).Error; err != nil {
		log.Printf("[NotificationService] ⚠️ ⚠️ ⚠️  PRELOAD FAILED: %v", err)
		log.Printf("[NotificationService] This means FromUser/Post will be nil in WebSocket payload!")
		// Don't fail the entire operation - notification is already created
	} else {
		log.Printf("[NotificationService] ✅ Preload successful")
		if notification.FromUser != nil {
			log.Printf("[NotificationService]    FromUser: id=%s, username=%s", notification.FromUser.ID, notification.FromUser.Username)
		} else {
			log.Printf("[NotificationService]    ⚠️  FromUser is NIL after preload!")
		}
		if notification.Post != nil {
			log.Printf("[NotificationService]    Post: id=%s", notification.Post.ID)
		} else {
			log.Printf("[NotificationService]    Post is nil (normal for follow/tip notifications)")
		}
	}

	// Publish to WebSocket (Redis pub/sub)
	// This is non-blocking and won't fail the notification creation if it fails
	log.Printf("[NotificationService] 📡 Publishing to WebSocket (Redis)...")
	if err := websocket.PublishNotification(s.cache, &notification); err != nil {
		// Log the error but don't fail the operation
		log.Printf("[NotificationService] ❌❌❌ WebSocket publish FAILED: %v", err)
		log.Printf("[NotificationService] Notification is still saved in DB and will be visible on page refresh")
	} else {
		log.Printf("[NotificationService] ✅✅✅ WebSocket publish SUCCESS")
		log.Printf("[NotificationService]    Channel: notifications:%s", params.UserID)
		log.Printf("[NotificationService]    Type: %s", params.Type)
	}

	log.Printf("========================================================\n")
	return &notification, nil
}

// DeleteNotification deletes a notification by criteria (used for unlike, unretweet, unfollow)
func (s *NotificationService) DeleteNotification(fromUserID uuid.UUID, targetUserID uuid.UUID, notificationType string, postID *uuid.UUID) error {
	query := s.db.Where("from_user_id = ? AND user_id = ? AND type = ?", fromUserID, targetUserID, notificationType)
	
	if postID != nil {
		query = query.Where("post_id = ?", postID)
	}

	result := query.Delete(&models.Notification{})
	
	if result.Error != nil {
		return fmt.Errorf("failed to delete notification: %w", result.Error)
	}

	if result.RowsAffected > 0 {
		log.Printf("[NotificationService] ✅ Deleted notification: type=%s, from=%s, to=%s, post=%v",
			notificationType, fromUserID, targetUserID, postID)
	}

	return nil
}

// DeleteNotificationsByPost deletes all notifications for a specific post (used when deleting comments/replies)
func (s *NotificationService) DeleteNotificationsByPost(postID uuid.UUID) error {
	result := s.db.Where("post_id = ?", postID).Delete(&models.Notification{})
	
	if result.Error != nil {
		return fmt.Errorf("failed to delete notifications by post: %w", result.Error)
	}

	if result.RowsAffected > 0 {
		log.Printf("[NotificationService] ✅ Deleted %d notifications for post %s", result.RowsAffected, postID)
	}

	return nil
}
