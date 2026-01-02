package api

import (
	"fmt"
	"time"

	"custom-backend/internal/database"
	"custom-backend/internal/models"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type PostUpdatesHandler struct {
	db *database.Database
}

func NewPostUpdatesHandler(db *database.Database) *PostUpdatesHandler {
	return &PostUpdatesHandler{
		db: db,
	}
}

// CreatePostUpdateRequest represents the request body for creating an update
type CreatePostUpdateRequest struct {
	Title      string   `json:"title"`              // ✅ Optional if media provided
	Content    *string  `json:"content,omitempty"`
	UpdateType string   `json:"updateType,omitempty"`
	MediaIDs   []string `json:"media_ids,omitempty"`
}

// UpdatePostUpdateRequest represents the request body for updating an update
type UpdatePostUpdateRequest struct {
	Title   *string `json:"title,omitempty"`
	Content *string `json:"content,omitempty"`
}

// GetPostUpdates returns all updates for a post
// GET /api/posts/:postId/updates?limit=50&offset=0
func (h *PostUpdatesHandler) GetPostUpdates(c *fiber.Ctx) error {
	postID, err := uuid.Parse(c.Params("postId"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid post ID",
		})
	}

	// Check if post exists
	var post models.Post
	if err := h.db.DB.First(&post, postID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Post not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch post",
		})
	}

	// Parse pagination params
	limit := c.QueryInt("limit", 50)
	offset := c.QueryInt("offset", 0)

	if limit > 100 {
		limit = 100
	}
	if limit < 1 {
		limit = 50
	}

	// Fetch updates ordered by created_at DESC (newest first)
	var updates []models.PostUpdate
	if err := h.db.DB.
		Preload("User").
		Preload("Media").
		Where("post_id = ?", postID).
		Order("created_at DESC").
		Limit(limit).
		Offset(offset).
		Find(&updates).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch post updates",
		})
	}

	// Convert to DTOs
	dtos := make([]models.PostUpdateDTO, len(updates))
	for i, update := range updates {
		dtos[i] = update.ToDTO()
	}

	fmt.Printf("[GetPostUpdates] ✅ Fetched %d updates for post %s\n", len(dtos), postID)

	return c.JSON(fiber.Map{
		"updates": dtos,
		"total":   len(dtos),
	})
}

// CreatePostUpdate creates a new update for a post
// POST /api/posts/:postId/updates
func (h *PostUpdatesHandler) CreatePostUpdate(c *fiber.Ctx) error {
	// Get authenticated user
	userID, ok := c.Locals("userID").(uuid.UUID)
	if !ok {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Missing authorization token",
		})
	}

	// Parse post ID
	postID, err := uuid.Parse(c.Params("postId"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid post ID",
		})
	}

	// Check if post exists and get owner
	var post models.Post
	if err := h.db.DB.First(&post, postID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Post not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch post",
		})
	}

	// Verify that the user is the post owner (or admin)
	var user models.User
	if err := h.db.DB.First(&user, userID).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch user",
		})
	}

	if post.UserID != userID && user.Role != "admin" {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Only the post owner can create updates",
		})
	}

	// Parse request body
	var req CreatePostUpdateRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// ✅ FIX: Require EITHER title OR media (not both empty)
	hasTitle := len(req.Title) >= 3
	hasMedia := len(req.MediaIDs) > 0
	
	if !hasTitle && !hasMedia {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Either title (min 3 chars) or media is required",
		})
	}

	// Validate title length if provided
	if len(req.Title) > 0 && len(req.Title) < 3 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Title must be at least 3 characters if provided",
		})
	}
	if len(req.Title) > 200 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Title must not exceed 200 characters",
		})
	}
	
	// Use default title if empty but has media
	title := req.Title
	if title == "" && hasMedia {
		title = "Update"
		fmt.Printf("[CreatePostUpdate] Using default title 'Update' for media-only update\n")
	}

	// Set default update type
	updateType := "status"
	if req.UpdateType != "" {
		updateType = req.UpdateType
	}

	// Create post update
	update := models.PostUpdate{
		ID:         uuid.New(),
		PostID:     postID,
		UserID:     userID,
		Title:      title, // ✅ Use title variable (may be default "Update")
		Content:    req.Content,
		UpdateType: updateType,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}

	if err := h.db.DB.Create(&update).Error; err != nil {
		fmt.Printf("[CreatePostUpdate] ❌ Failed to create update: %v\n", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to create post update",
		})
	}

	// Link media to update if media_ids provided
	if len(req.MediaIDs) > 0 {
		for _, mediaIDStr := range req.MediaIDs {
			mediaID, err := uuid.Parse(mediaIDStr)
			if err != nil {
				fmt.Printf("[CreatePostUpdate] ⚠️  Invalid media ID: %s\n", mediaIDStr)
				continue
			}

			// Verify media exists and belongs to the user
			var media models.Media
			if err := h.db.DB.Where("id = ? AND user_id = ?", mediaID, userID).First(&media).Error; err != nil {
				fmt.Printf("[CreatePostUpdate] ⚠️  Media not found or doesn't belong to user: %s\n", mediaID)
				continue
			}

			// Link media to update
			if err := h.db.DB.Model(&media).Update("update_id", update.ID).Error; err != nil {
				fmt.Printf("[CreatePostUpdate] ⚠️  Failed to link media %s to update: %v\n", mediaID, err)
				continue
			}

			fmt.Printf("[CreatePostUpdate] ✅ Linked media %s to update %s\n", mediaID, update.ID)
		}
	}

	// Load user info and media for response
	if err := h.db.DB.Preload("User").Preload("Media").First(&update, update.ID).Error; err != nil {
		fmt.Printf("[CreatePostUpdate] ⚠️  Failed to load user info: %v\n", err)
	}

	fmt.Printf("[CreatePostUpdate] ✅ Created update for post %s by user %s with %d media\n", postID, userID, len(update.Media))

	// Return DTO
	dto := update.ToDTO()
	return c.Status(fiber.StatusCreated).JSON(dto)
}

// UpdatePostUpdate updates an existing post update
// PATCH /api/posts/:postId/updates/:id
func (h *PostUpdatesHandler) UpdatePostUpdate(c *fiber.Ctx) error {
	// Get authenticated user
	userID, ok := c.Locals("userID").(uuid.UUID)
	if !ok {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Missing authorization token",
		})
	}

	// Parse IDs
	postID, err := uuid.Parse(c.Params("postId"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid post ID",
		})
	}

	updateID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid update ID",
		})
	}

	// Check if update exists
	var update models.PostUpdate
	if err := h.db.DB.Where("id = ? AND post_id = ?", updateID, postID).First(&update).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Update not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch update",
		})
	}

	// Verify that the user is the owner (or admin)
	var user models.User
	if err := h.db.DB.First(&user, userID).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch user",
		})
	}

	if update.UserID != userID && user.Role != "admin" {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Only the update owner can edit this update",
		})
	}

	// Parse request body
	var req UpdatePostUpdateRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Update fields
	updates := make(map[string]interface{})
	if req.Title != nil {
		if len(*req.Title) < 3 {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Title must be at least 3 characters",
			})
		}
		if len(*req.Title) > 200 {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Title must not exceed 200 characters",
			})
		}
		updates["title"] = *req.Title
	}
	if req.Content != nil {
		updates["content"] = *req.Content
	}
	updates["updated_at"] = time.Now()

	// Apply updates
	if err := h.db.DB.Model(&update).Updates(updates).Error; err != nil {
		fmt.Printf("[UpdatePostUpdate] ❌ Failed to update: %v\n", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to update post update",
		})
	}

	// Load updated data with user info
	if err := h.db.DB.Preload("User").First(&update, updateID).Error; err != nil {
		fmt.Printf("[UpdatePostUpdate] ⚠️  Failed to load updated data: %v\n", err)
	}

	fmt.Printf("[UpdatePostUpdate] ✅ Updated update %s\n", updateID)

	// Return DTO
	dto := update.ToDTO()
	return c.Status(fiber.StatusOK).JSON(dto)
}

// DeletePostUpdate deletes a post update
// DELETE /api/posts/:postId/updates/:id
func (h *PostUpdatesHandler) DeletePostUpdate(c *fiber.Ctx) error {
	// Get authenticated user
	userID, ok := c.Locals("userID").(uuid.UUID)
	if !ok {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Missing authorization token",
		})
	}

	// Parse IDs
	postID, err := uuid.Parse(c.Params("postId"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid post ID",
		})
	}

	updateID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid update ID",
		})
	}

	// Check if update exists
	var update models.PostUpdate
	if err := h.db.DB.Where("id = ? AND post_id = ?", updateID, postID).First(&update).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "Update not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch update",
		})
	}

	// Verify that the user is the owner (or admin)
	var user models.User
	if err := h.db.DB.First(&user, userID).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to fetch user",
		})
	}

	if update.UserID != userID && user.Role != "admin" {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "Only the update owner can delete this update",
		})
	}

	// Delete the update
	if err := h.db.DB.Delete(&update).Error; err != nil {
		fmt.Printf("[DeletePostUpdate] ❌ Failed to delete: %v\n", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to delete post update",
		})
	}

	fmt.Printf("[DeletePostUpdate] ✅ Deleted update %s\n", updateID)

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"success": true,
		"message": "Update deleted successfully",
	})
}
