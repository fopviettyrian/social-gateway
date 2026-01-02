package websocket

import (
	"context"
	"encoding/json"
	"fmt"

	"custom-backend/internal/cache"
	"custom-backend/internal/models"
)

// PublishNotification публикует уведомление в Redis для WebSocket broadcast
// Вызывается из других пакетов (services, handlers) для отправки уведомлений онлайн пользователям
func PublishNotification(cache *cache.Cache, notification *models.Notification) error {
	ctx := context.Background()

	fmt.Printf("\n========== [WebSocket Publisher] PublishNotification START ==========\n")
	fmt.Printf("Notification ID: %s\n", notification.ID)
	fmt.Printf("User ID: %s (will receive notification)\n", notification.UserID)
	fmt.Printf("Type: %s\n", notification.Type)
	
	// Создаем payload с явным включением from_user для фронтенд toast
	payload := map[string]interface{}{
		"id":         notification.ID,
		"user_id":    notification.UserID,
		"type":       notification.Type,
		"is_read":    notification.Read,
		"created_at": notification.CreatedAt,
	}

	// Добавляем опциональные поля
	if notification.PostID != nil {
		payload["post_id"] = notification.PostID
	}
	if notification.TipID != nil {
		payload["tip_id"] = notification.TipID
	}

	// Добавляем from_user если есть (критично для rich toast notifications)
	if notification.FromUser != nil {
		fmt.Printf("✅ FromUser present: id=%s, username=%s\n", notification.FromUser.ID, notification.FromUser.Username)
		payload["from_user"] = map[string]interface{}{
			"id":           notification.FromUser.ID,
			"username":     notification.FromUser.Username,
			"display_name": notification.FromUser.DisplayName,
			"avatar_url":   notification.FromUser.AvatarURL,
			"verified":     notification.FromUser.Verified,
		}
	} else {
		fmt.Printf("⚠️ ⚠️ ⚠️  FromUser is NIL - notification won't have sender info!\n")
	}

	// Сериализуем payload
	data, err := json.Marshal(payload)
	if err != nil {
		fmt.Printf("❌ JSON Marshal failed: %v\n", err)
		fmt.Printf("========================================================\n\n")
		return fmt.Errorf("failed to marshal notification payload: %w", err)
	}

	fmt.Printf("📦 Payload JSON: %s\n", string(data))
	
	// Публикуем в Redis канал пользователя
	channel := fmt.Sprintf("notifications:%s", notification.UserID)
	fmt.Printf("📡 Publishing to Redis channel: %s\n", channel)
	
	err = cache.Client.Publish(
		ctx,
		channel,
		string(data),
	).Err()

	if err != nil {
		fmt.Printf("❌❌❌ Redis Publish FAILED: %v\n", err)
		fmt.Printf("========================================================\n\n")
		return fmt.Errorf("failed to publish notification: %w", err)
	}

	fmt.Printf("✅✅✅ Redis Publish SUCCESS\n")
	fmt.Printf("========================================================\n\n")
	return nil
}
