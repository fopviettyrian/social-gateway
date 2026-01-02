package api

import (
	"custom-backend/internal/database"
	"custom-backend/internal/models"
	"custom-backend/pkg/middleware"
	"log"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

type PostMenuHandler struct {
	db *database.Database
}

func NewPostMenuHandler(db *database.Database) *PostMenuHandler {
	return &PostMenuHandler{
		db: db,
	}
}

// PinPost закрепляет пост (только свой пост)
// POST /api/posts/:postId/pin
func (h *PostMenuHandler) PinPost(c *fiber.Ctx) error {
	// TODO: Implement when PinnedPost model is created
	return c.Status(fiber.StatusNotImplemented).JSON(fiber.Map{
		"error": "Pin functionality not implemented yet",
	})
}

// UnpinPost открепляет пост
// DELETE /api/posts/:postId/pin
func (h *PostMenuHandler) UnpinPost(c *fiber.Ctx) error {
	// TODO: Implement when PinnedPost model is created
	return c.Status(fiber.StatusNotImplemented).JSON(fiber.Map{
		"error": "Unpin functionality not implemented yet",
	})
}

// DeletePost удаляет пост (свой или любой для администратора)
// DELETE /api/posts/:postId
func (h *PostMenuHandler) DeletePost(c *fiber.Ctx) error {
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

	postID, err := uuid.Parse(c.Params("postId"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid post ID",
		})
	}

	// Получаем роль пользователя
	var user models.User
	if err := h.db.DB.Where("id = ?", userID).First(&user).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to get user info",
		})
	}

	// Проверяем что пост существует (и, при желании, не удален)
	var post models.Post
	if err := h.db.DB.
		Where("id = ?", postID).
		Where("is_deleted = ?", false).
		First(&post).Error; err != nil {

		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Post not found",
		})
	}

	// Проверяем права на удаление (владелец поста или администратор)
	if post.UserID != userID && user.Role != "admin" {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "You don't have permission to delete this post",
		})
	}

	// Удаляем связанные данные (как и раньше)
	// 1. Удаляем лайки
	h.db.DB.Where("post_id = ?", postID).Delete(&models.Like{})

	// 2. Удаляем медиа файлы
	var media []models.Media
	h.db.DB.Where("post_id = ?", postID).Find(&media)
	for _, m := range media {
		// TODO: удалить файлы из хранилища
		h.db.DB.Delete(&m)
	}

	// 3. Удаляем комментарии (reply_to_id)
	h.db.DB.Where("reply_to_id = ?", postID).Delete(&models.Post{})

	// 4. Soft delete самого поста: is_deleted = true, deleted_at = NOW()
	now := time.Now()
	if err := h.db.DB.Model(&post).Updates(map[string]interface{}{
		"is_deleted": true,
		"deleted_at": now,
	}).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to delete post",
		})
	}

	// 5. Запрашиваем пост ещё раз (в уже обновлённом состоянии)
	if err := h.db.DB.
		Where("id = ?", postID).
		First(&post).Error; err != nil {

		// Теоретически не должно происходить, но обработаем
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch deleted post",
		})
	}

	// Возвращаем JSON со снепшотом удалённого поста
	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"success": true,
		"post":    post,
	})
}
// ReportPost создает жалобу на пост
// POST /api/posts/:postId/report
func (h *PostMenuHandler) ReportPost(c *fiber.Ctx) error {
	// 1. Get reporter user ID from JWT
	userID, err := middleware.GetUserID(c)
	if err != nil {
		log.Printf("❌ [ReportPost] Failed to get user ID: %v", err)
		return err
	}

	// 2. Parse request body
	var req struct {
		TargetType string `json:"targetType"`
		TargetID   string `json:"targetId"`
		ReasonCode string `json:"reasonCode"`
		ReasonText string `json:"reasonText"`
	}
	if err := c.BodyParser(&req); err != nil {
		log.Printf("❌ [ReportPost] Failed to parse body: %v", err)
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	log.Printf("📋 [ReportPost] Report request - User: %s, TargetType: %s, TargetID: %s, Reason: %s",
		userID, req.TargetType, req.TargetID, req.ReasonCode)

	// 3. Validate target type
	if req.TargetType != "post" {
		log.Printf("❌ [ReportPost] Invalid target type: %s", req.TargetType)
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid target type. Only 'post' is currently supported",
		})
	}

	// 4. Parse and validate target ID (UUID)
	targetID, err := uuid.Parse(req.TargetID)
	if err != nil {
		log.Printf("❌ [ReportPost] Invalid target ID: %s, error: %v", req.TargetID, err)
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid target ID format",
		})
	}

	// 5. Validate reason code
	validReasons := []string{"spam", "scam", "harassment", "hate", "nudity", "violence", "copyright", "other"}
	isValid := false
	for _, r := range validReasons {
		if req.ReasonCode == r {
			isValid = true
			break
		}
	}
	if !isValid {
		log.Printf("❌ [ReportPost] Invalid reason code: %s", req.ReasonCode)
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error":        "Invalid reason code",
			"valid_codes":  validReasons,
		})
	}

	// 6. Check if post exists and is not deleted
	var post models.Post
	if err := h.db.DB.Where("id = ? AND is_deleted = ?", targetID, false).First(&post).Error; err != nil {
		log.Printf("❌ [ReportPost] Post not found or deleted: %s", targetID)
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Post not found",
		})
	}

	log.Printf("✅ [ReportPost] Post found: %s (Author: %s)", targetID, post.UserID)

	// 7. Create report (unique constraint will prevent duplicates)
	report := models.Report{
		ReporterUserID: userID,
		TargetType:     req.TargetType,
		TargetID:       targetID,
		ReasonCode:     req.ReasonCode,
		ReasonText:     req.ReasonText,
		Status:         "pending",
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
	}

	if err := h.db.DB.Create(&report).Error; err != nil {
		// Check for unique constraint violation
		if strings.Contains(err.Error(), "unique_report") || strings.Contains(err.Error(), "duplicate key") {
			log.Printf("⚠️  [ReportPost] User %s already reported post %s", userID, targetID)
			return c.Status(fiber.StatusConflict).JSON(fiber.Map{
				"error":   "already_reported",
				"message": "You have already reported this content",
			})
		}
		log.Printf("❌ [ReportPost] Database error: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to create report",
		})
	}

	log.Printf("✅ [ReportPost] Report created successfully - ID: %s", report.ID)

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"success": true,
		"report": fiber.Map{
			"id":         report.ID,
			"status":     report.Status,
			"created_at": report.CreatedAt,
		},
	})
}

// BlockUser blocks a user
// POST /api/users/:userId/block
func (h *PostMenuHandler) BlockUser(c *fiber.Ctx) error {
	// Get current user ID from JWT middleware
	userIDInterface := c.Locals("userID")
	currentUserID, ok := userIDInterface.(uuid.UUID)
	if !ok {
		// Try to convert from string
		userIDStr, strOk := userIDInterface.(string)
		if !strOk {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Invalid user ID format",
			})
		}
		var err error
		currentUserID, err = uuid.Parse(userIDStr)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Invalid user ID",
			})
		}
	}

	id := c.Params("userId")
	
	var targetUserID uuid.UUID
	var targetUser models.User
	
	// Try parse as UUID first
	if parsedUUID, err := uuid.Parse(id); err == nil {
		// It's a UUID - look up user by ID
		targetUserID = parsedUUID
		if err := h.db.DB.First(&targetUser, "id = ?", targetUserID).Error; err != nil {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "User not found",
			})
		}
	} else {
		// Not a UUID - treat as username (remove @ if present)
		username := strings.TrimPrefix(id, "@")
		if err := h.db.DB.Where("username = ?", username).First(&targetUser).Error; err != nil {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "User not found",
			})
		}
		targetUserID = targetUser.ID
	}

	// Validate: Cannot block yourself
	if currentUserID == targetUserID {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Cannot block yourself",
		})
	}

	// Check if already blocked (idempotent - return success if already blocked)
	var existingBlock models.UserBlock
	err := h.db.DB.Where("blocker_id = ? AND blocked_id = ?", currentUserID, targetUserID).
		First(&existingBlock).Error
	if err == nil {
		// Already blocked - return success (idempotent)
		return c.Status(fiber.StatusOK).JSON(fiber.Map{
			"success":   true,
			"blockerId": currentUserID,
			"blockedId": targetUserID,
			"message":   "User already blocked",
		})
	}

	// Create new block
	block := models.UserBlock{
		BlockerID: currentUserID,
		BlockedID: targetUserID,
		CreatedAt: time.Now(),
	}

	if err := h.db.DB.Create(&block).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to block user",
		})
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"success":   true,
		"blockerId": currentUserID,
		"blockedId": targetUserID,
	})
}

// UnblockUser unblocks a user
// DELETE /api/users/:userId/block
func (h *PostMenuHandler) UnblockUser(c *fiber.Ctx) error {
	// Get current user ID from JWT middleware
	userIDInterface := c.Locals("userID")
	currentUserID, ok := userIDInterface.(uuid.UUID)
	if !ok {
		// Try to convert from string
		userIDStr, strOk := userIDInterface.(string)
		if !strOk {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Invalid user ID format",
			})
		}
		var err error
		currentUserID, err = uuid.Parse(userIDStr)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Invalid user ID",
			})
		}
	}

	id := c.Params("userId")
	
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
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "User not found",
			})
		}
		targetUserID = user.ID
	}

	// Find and delete the block
	result := h.db.DB.Where("blocker_id = ? AND blocked_id = ?", currentUserID, targetUserID).
		Delete(&models.UserBlock{})

	if result.Error != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to unblock user",
		})
	}

	if result.RowsAffected == 0 {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Block not found",
		})
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"success": true,
		"message": "User unblocked successfully",
	})
}

// GetBlockedUsers returns list of blocked users
// GET /api/users/blocked
func (h *PostMenuHandler) GetBlockedUsers(c *fiber.Ctx) error {
	log.Printf("✅ [GetBlockedUsers] HIT /api/users/blocked (CORRECT HANDLER)")
	log.Printf("📋 [GetBlockedUsers] Request received - Query params: %s", c.Request().URI().QueryString())
	
	// Get current user ID from JWT middleware (using helper function)
	log.Printf("📋 [GetBlockedUsers] Calling middleware.GetUserID()...")
	currentUserID, err := middleware.GetUserID(c)
	if err != nil {
		log.Printf("❌ [GetBlockedUsers] Failed to get user ID from context: %v", err)
		
		// Check if it's a fiber.Error with specific status code
		if fiberErr, ok := err.(*fiber.Error); ok {
			log.Printf("❌ [GetBlockedUsers] Returning %d: %s", fiberErr.Code, fiberErr.Message)
			return c.Status(fiberErr.Code).JSON(fiber.Map{
				"error": fiberErr.Message,
			})
		}
		
		// Fallback to 500 for unexpected errors
		log.Printf("❌ [GetBlockedUsers] Unexpected error type, returning 500")
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to authenticate user",
		})
	}

	log.Printf("✅ [GetBlockedUsers] User ID extracted: %s", currentUserID)

	// Pagination
	limit := c.QueryInt("limit", 20)
	offset := c.QueryInt("offset", 0)
	if limit > 100 {
		limit = 100
	}
	log.Printf("📋 [GetBlockedUsers] Pagination - limit: %d, offset: %d", limit, offset)

	// Get blocks with blocked user details
	var blocks []models.UserBlock
	log.Printf("📋 [GetBlockedUsers] Querying database for blocker_id: %s", currentUserID)
	if err := h.db.DB.Where("blocker_id = ?", currentUserID).
		Preload("Blocked").
		Order("created_at DESC").
		Limit(limit).
		Offset(offset).
		Find(&blocks).Error; err != nil {
		log.Printf("❌ [GetBlockedUsers] Database error: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch blocked users",
		})
	}
	log.Printf("📋 [GetBlockedUsers] Found %d blocked users", len(blocks))

	// Count total blocked users
	var total int64
	h.db.DB.Model(&models.UserBlock{}).Where("blocker_id = ?", currentUserID).Count(&total)
	log.Printf("📋 [GetBlockedUsers] Total blocked users: %d", total)

	// Extract blocked users
	blockedUsers := make([]models.PublicUser, len(blocks))
	for i, block := range blocks {
		blockedUsers[i] = block.Blocked.ToPublic()
	}

	log.Printf("✅ [GetBlockedUsers] Returning %d blocked users", len(blockedUsers))
	// Return array directly (frontend expects User[] not an object)
	return c.JSON(blockedUsers)
}

// CopyPostLink возвращает ссылку на пост
// GET /api/posts/:postId/link
func (h *PostMenuHandler) CopyPostLink(c *fiber.Ctx) error {
	postID := c.Params("postId")

	// Проверяем что пост существует
	var post models.Post
	if err := h.db.DB.Where("id = ?", postID).First(&post).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Post not found",
		})
	}

	// Формируем ссылку (здесь нужен актуальный домен из конфига)
	// TODO: получить домен из конфига
	link := "https://yourdomain.com/posts/" + postID

	return c.JSON(fiber.Map{
		"link": link,
	})
}

// GetPinnedPost возвращает закрепленный пост пользователя
// GET /api/users/:userId/pinned-post
func (h *PostMenuHandler) GetPinnedPost(c *fiber.Ctx) error {
	// TODO: Implement when PinnedPost model is created
	return c.Status(fiber.StatusNotImplemented).JSON(fiber.Map{
		"error": "Get pinned post functionality not implemented yet",
	})
}
