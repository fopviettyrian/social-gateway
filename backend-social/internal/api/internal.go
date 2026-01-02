package api

import (
	"fmt"
	"time"

	"github.com/gofiber/fiber/v2"

	"custom-backend/pkg/monitoring"
)

// InternalHandler handles internal operations (testing, deployments, etc.)
type InternalHandler struct {
	telegram *monitoring.TelegramNotifier
}

// NewInternalHandler creates a new internal operations handler
func NewInternalHandler(telegram *monitoring.TelegramNotifier) *InternalHandler {
	return &InternalHandler{
		telegram: telegram,
	}
}

// TestTelegramTopicsRequest для тестирования всех топиков
type TestTelegramTopicsRequest struct {
	Message string `json:"message"`
}

// TestTelegramTopics тестирует отправку сообщений во все топики
func (h *InternalHandler) TestTelegramTopics(c *fiber.Ctx) error {
	if h.telegram == nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
			"error": "Telegram notifications not configured",
		})
	}

	var req TestTelegramTopicsRequest
	if err := c.BodyParser(&req); err != nil {
		req.Message = "Test message"
	}

	timestamp := time.Now().Format("15:04:05 02.01.2006")

	// Тестируем все топики
	topics := map[string]int{
		"🆕 Пользователи":       monitoring.TopicUsers,
		"📦 Marketplace":        monitoring.TopicMarketplace,
		"⚠️ Модерация":          monitoring.TopicModeration,
		"🔥 Ошибки":             monitoring.TopicErrors,
		"💰 Платежи":            monitoring.TopicPayments,
		"🚀 Деплои":             monitoring.TopicDeployments,
	}

	results := make(map[string]interface{})

	for name, topicID := range topics {
		message := fmt.Sprintf(
			"<b>🧪 ТЕСТ ТОПИКА</b>\n\n"+
				"Топик: %s\n"+
				"Message: %s\n"+
				"Время: %s",
			name, req.Message, timestamp,
		)

		err := h.telegram.SendMessage(message, topicID)
		if err != nil {
			results[name] = fiber.Map{
				"topic_id": topicID,
				"status":   "failed",
				"error":    err.Error(),
			}
		} else {
			results[name] = fiber.Map{
				"topic_id": topicID,
				"status":   "success",
			}
		}
	}

	return c.JSON(fiber.Map{
		"message": "Test messages sent to all topics",
		"results": results,
	})
}

// DeploymentNotificationRequest для уведомления о деплое
type DeploymentNotificationRequest struct {
	Environment     string `json:"environment"`     // production, staging, development
	Status          string `json:"status"`          // success, failed, in_progress
	FrontendVersion string `json:"frontend_version"` // версия фронтенда (commit hash, tag)
	BackendVersion  string `json:"backend_version"`  // версия бэкенда
	DatabaseVersion string `json:"database_version"` // версия миграций БД
	DeployedBy      string `json:"deployed_by"`      // кто задеплоил
	Message         string `json:"message"`          // дополнительная информация
}

// NotifyDeployment отправляет уведомление о деплое
func (h *InternalHandler) NotifyDeployment(c *fiber.Ctx) error {
	if h.telegram == nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
			"error": "Telegram notifications not configured",
		})
	}

	var req DeploymentNotificationRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Определяем emoji статуса
	statusEmoji := map[string]string{
		"success":     "✅",
		"failed":      "❌",
		"in_progress": "⏳",
	}[req.Status]

	if statusEmoji == "" {
		statusEmoji = "ℹ️"
	}

	timestamp := time.Now().Format("15:04:05 02.01.2006")

	// Формируем сообщение
	message := fmt.Sprintf(
		"🚀 <b>ДЕПЛОЙ: %s</b>\n\n"+
			"Статус: %s <b>%s</b>\n"+
			"Окружение: <code>%s</code>\n\n"+
			"<b>Версии:</b>\n"+
			"• Frontend: <code>%s</code>\n"+
			"• Backend: <code>%s</code>\n"+
			"• Database: <code>%s</code>\n\n"+
			"Задеплоил: %s\n"+
			"Время: %s",
		req.Environment,
		statusEmoji, req.Status,
		req.Environment,
		req.FrontendVersion,
		req.BackendVersion,
		req.DatabaseVersion,
		req.DeployedBy,
		timestamp,
	)

	if req.Message != "" {
		message += fmt.Sprintf("\n\n📝 %s", req.Message)
	}

	// Отправляем в топик деплоев
	err := h.telegram.SendMessage(message, monitoring.TopicDeployments)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to send Telegram notification",
		})
	}

	return c.JSON(fiber.Map{
		"message": "Deployment notification sent successfully",
	})
}

// HealthCheckWithVersions проверка здоровья с версиями
func (h *InternalHandler) HealthCheckWithVersions(c *fiber.Ctx) error {
	return c.JSON(fiber.Map{
		"status":  "ok",
		"service": "tyrian-backend",
		"time":    time.Now().Format(time.RFC3339),
		"version": fiber.Map{
			"backend":  "1.0.0", // TODO: вынести в конфиг или ENV
			"database": "027",   // последняя миграция
		},
	})
}
