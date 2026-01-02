package middleware

import (
	"log"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// RequireEmailVerified middleware blocks access to sensitive endpoints
// if the user's email is not verified (is_email_verified=false)
func RequireEmailVerified(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		// Get user ID from context (set by JWT middleware)
		userID := c.Locals("userID")
		if userID == nil {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"error": "User not authenticated",
			})
		}

		// CRITICAL: Handle both uuid.UUID and string types
		// Different JWT middlewares may set different types
		var uid uuid.UUID
		switch v := userID.(type) {
		case uuid.UUID:
			uid = v
		case string:
			parsed, err := uuid.Parse(v)
			if err != nil {
				return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
					"error": "Invalid user ID format",
				})
			}
			uid = parsed
		default:
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"error": "Invalid user ID type",
			})
		}

		// Query database for email verification status
		var isEmailVerified bool
		err := db.Table("users").
			Select("is_email_verified").
			Where("id = ?", uid).
			Scan(&isEmailVerified).Error

		if err != nil {
			if err == gorm.ErrRecordNotFound {
				return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
					"error": "User not found",
				})
			}
			log.Printf("❌ [EMAIL_GUARD] DB error checking email verification for user=%s: %v", uid, err)
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"error": "Failed to verify email status",
			})
		}

		// If email is not verified, block access
		if !isEmailVerified {
			log.Printf("🚫 [EMAIL_GUARD] Blocked user=%s path=%s reason=NOT_VERIFIED", uid, c.Path())
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
				"error":                      "Email verification required",
				"code":                       "EMAIL_VERIFICATION_REQUIRED",
				"email_verification_required": true,
			})
		}

		// Email is verified, proceed
		return c.Next()
	}
}
