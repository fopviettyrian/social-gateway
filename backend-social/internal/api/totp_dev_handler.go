package api

import (
	"custom-backend/internal/cache"
	"custom-backend/internal/models"
	"custom-backend/pkg/utils"
	"os"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// TOTPDevHandler handles dev-only TOTP helper endpoints
type TOTPDevHandler struct {
	db    *gorm.DB
	cache *cache.Cache
}

// NewTOTPDevHandler creates a new dev-only TOTP handler
func NewTOTPDevHandler(db *gorm.DB, cache *cache.Cache) *TOTPDevHandler {
	return &TOTPDevHandler{
		db:    db,
		cache: cache,
	}
}

// GetCurrentCode returns the current TOTP code for the authenticated user (DEV ONLY)
// This endpoint is ONLY for E2E testing and should NEVER be enabled in production
func (h *TOTPDevHandler) GetCurrentCode(c *fiber.Ctx) error {
	// CRITICAL: Only allow in development
	env := os.Getenv("ENV")
	if env != "development" {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "This endpoint is only available in development mode",
		})
	}

	// Get user ID from JWT middleware
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "User not authenticated",
		})
	}

	// Parse UUID
	var uid uuid.UUID
	switch v := userID.(type) {
	case uuid.UUID:
		uid = v
	case string:
		parsed, err := uuid.Parse(v)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Invalid user ID",
			})
		}
		uid = parsed
	default:
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid user ID type",
		})
	}

	// Get user from database
	var user models.User
	if err := h.db.First(&user, "id = ?", uid).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "User not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Database error",
		})
	}

	// Check if TOTP is enabled
	if !user.TOTPEnabled {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error":        "TOTP is not enabled for this user",
			"totp_enabled": false,
		})
	}

	// Check if secret exists
	if user.TOTPSecret == "" {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "TOTP secret not found",
		})
	}

	// Decrypt the TOTP secret
	secret, err := utils.DecryptString(user.TOTPSecret)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error":   "Failed to decrypt TOTP secret",
			"details": err.Error(),
		})
	}

	// Generate current TOTP code
	code, err := utils.GenerateTOTPCode(secret)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to generate TOTP code",
		})
	}

	// Return the current code (DEV ONLY - never log the secret itself)
	return c.JSON(fiber.Map{
		"totp_code":    code,
		"totp_enabled": true,
		"user_id":      uid.String(),
		"dev_warning":  "This endpoint is for testing only and must not be used in production",
	})
}

// DebugTOTPStatus returns detailed TOTP status for debugging (DEV ONLY)
func (h *TOTPDevHandler) DebugTOTPStatus(c *fiber.Ctx) error {
	// CRITICAL: Only allow in development
	env := os.Getenv("ENV")
	if env != "development" {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"error": "This endpoint is only available in development mode",
		})
	}

	// Get user ID from JWT middleware
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "User not authenticated",
		})
	}

	// Parse UUID
	var uid uuid.UUID
	switch v := userID.(type) {
	case uuid.UUID:
		uid = v
	case string:
		parsed, err := uuid.Parse(v)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "Invalid user ID",
			})
		}
		uid = parsed
	default:
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid user ID type",
		})
	}

	// Get user from database
	var user models.User
	if err := h.db.First(&user, "id = ?", uid).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "User not found",
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Database error",
		})
	}

	// Build debug response
	response := fiber.Map{
		"user_id":      uid.String(),
		"totp_enabled": user.TOTPEnabled,
		"has_secret":   user.TOTPSecret != "",
	}

	// If TOTP is enabled, test decryption
	if user.TOTPEnabled && user.TOTPSecret != "" {
		_, err := utils.DecryptString(user.TOTPSecret)
		if err != nil {
			response["can_decrypt"] = false
			response["decrypt_error"] = err.Error()
		} else {
			response["can_decrypt"] = true
			response["decrypt_error"] = nil
		}
	}

	// Check if ENCRYPTION_KEY is configured
	response["encryption_key_configured"] = utils.IsEncryptionConfigured()

	return c.JSON(response)
}
