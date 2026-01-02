package api

import (
	"log"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// DraftData represents the structure of a draft
type DraftData struct {
	ProductType string                 `json:"product_type"`
	Data        map[string]interface{} `json:"data"`
	UpdatedAt   time.Time              `json:"updated_at"`
}

// ProductDraft represents a saved product draft in the database
type ProductDraft struct {
	ID          uuid.UUID              `gorm:"type:uuid;primary_key;default:gen_random_uuid()" json:"id"`
	UserID      uuid.UUID              `gorm:"type:uuid;not null;index" json:"user_id"`
	ProductType string                 `gorm:"size:50;not null" json:"product_type"`
	DraftData   map[string]interface{} `gorm:"type:jsonb" json:"draft_data"`
	CreatedAt   time.Time              `gorm:"default:CURRENT_TIMESTAMP" json:"created_at"`
	UpdatedAt   time.Time              `gorm:"default:CURRENT_TIMESTAMP" json:"updated_at"`
}

// TableName specifies the table name for ProductDraft
func (ProductDraft) TableName() string {
	return "product_drafts"
}

// DraftsHandler handles product draft operations
type DraftsHandler struct {
	db *gorm.DB
}

// NewDraftsHandler creates a new drafts handler
func NewDraftsHandler(db *gorm.DB) *DraftsHandler {
	return &DraftsHandler{
		db: db,
	}
}

// ListDrafts returns all drafts for the current user
// GET /api/products/drafts
func (h *DraftsHandler) ListDrafts(c *fiber.Ctx) error {
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	var drafts []ProductDraft
	if err := h.db.Where("user_id = ?", userID).
		Order("updated_at DESC").
		Find(&drafts).Error; err != nil {
		log.Printf("[ListDrafts] Database error: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to fetch drafts",
		})
	}

	// Convert to response format
	result := make([]fiber.Map, 0, len(drafts))
	for _, draft := range drafts {
		result = append(result, fiber.Map{
			"product_type": draft.ProductType,
			"data":         draft.DraftData,
			"updated_at":   draft.UpdatedAt,
		})
	}

	return c.JSON(fiber.Map{
		"drafts": result,
	})
}

// GetDraft returns a specific draft by product type
// GET /api/products/drafts/:productType
func (h *DraftsHandler) GetDraft(c *fiber.Ctx) error {
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	productType := c.Params("productType")
	if productType == "" {
		return c.Status(400).JSON(fiber.Map{
			"error": "Product type is required",
		})
	}

	var draft ProductDraft
	err := h.db.Where("user_id = ? AND product_type = ?", userID, productType).
		First(&draft).Error

	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(404).JSON(fiber.Map{
				"error": "Draft not found",
			})
		}
		log.Printf("[GetDraft] Database error: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to fetch draft",
		})
	}

	return c.JSON(fiber.Map{
		"product_type": draft.ProductType,
		"data":         draft.DraftData,
		"updated_at":   draft.UpdatedAt,
	})
}

// SaveDraft saves or updates a draft (upsert)
// POST /api/products/drafts
func (h *DraftsHandler) SaveDraft(c *fiber.Ctx) error {
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	var req struct {
		ProductType string                 `json:"product_type"`
		Data        map[string]interface{} `json:"data"`
	}

	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	if req.ProductType == "" {
		return c.Status(400).JSON(fiber.Map{
			"error": "Product type is required",
		})
	}

	// Check draft limit (max 10 drafts per user)
	var count int64
	h.db.Model(&ProductDraft{}).Where("user_id = ?", userID).Count(&count)
	
	// Check if this draft already exists
	var existingDraft ProductDraft
	err := h.db.Where("user_id = ? AND product_type = ?", userID, req.ProductType).
		First(&existingDraft).Error
	
	isUpdate := err == nil

	if !isUpdate && count >= 10 {
		return c.Status(400).JSON(fiber.Map{
			"error": "Maximum 10 drafts allowed per user",
		})
	}

	now := time.Now()

	if isUpdate {
		// Update existing draft
		existingDraft.DraftData = req.Data
		existingDraft.UpdatedAt = now

		if err := h.db.Save(&existingDraft).Error; err != nil {
			log.Printf("[SaveDraft] Failed to update draft: %v", err)
			return c.Status(500).JSON(fiber.Map{
				"error": "Failed to save draft",
			})
		}

		return c.JSON(fiber.Map{
			"message":      "Draft updated successfully",
			"product_type": existingDraft.ProductType,
			"updated_at":   existingDraft.UpdatedAt,
		})
	}

	// Create new draft
	draft := ProductDraft{
		ID:          uuid.New(),
		UserID:      userID.(uuid.UUID),
		ProductType: req.ProductType,
		DraftData:   req.Data,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if err := h.db.Create(&draft).Error; err != nil {
		log.Printf("[SaveDraft] Failed to create draft: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to save draft",
		})
	}

	return c.Status(201).JSON(fiber.Map{
		"message":      "Draft saved successfully",
		"product_type": draft.ProductType,
		"updated_at":   draft.UpdatedAt,
	})
}

// DeleteDraft deletes a specific draft
// DELETE /api/products/drafts/:productType
func (h *DraftsHandler) DeleteDraft(c *fiber.Ctx) error {
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	productType := c.Params("productType")
	if productType == "" {
		return c.Status(400).JSON(fiber.Map{
			"error": "Product type is required",
		})
	}

	result := h.db.Where("user_id = ? AND product_type = ?", userID, productType).
		Delete(&ProductDraft{})

	if result.Error != nil {
		log.Printf("[DeleteDraft] Database error: %v", result.Error)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to delete draft",
		})
	}

	if result.RowsAffected == 0 {
		return c.Status(404).JSON(fiber.Map{
			"error": "Draft not found",
		})
	}

	return c.JSON(fiber.Map{
		"message": "Draft deleted successfully",
	})
}

// DeleteAllDrafts deletes all drafts for the current user
// DELETE /api/products/drafts
func (h *DraftsHandler) DeleteAllDrafts(c *fiber.Ctx) error {
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	result := h.db.Where("user_id = ?", userID).Delete(&ProductDraft{})

	if result.Error != nil {
		log.Printf("[DeleteAllDrafts] Database error: %v", result.Error)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to delete drafts",
		})
	}

	return c.JSON(fiber.Map{
		"message": "All drafts deleted successfully",
		"count":   result.RowsAffected,
	})
}
