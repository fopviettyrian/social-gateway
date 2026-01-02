package middleware

import (
	"log"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"custom-backend/internal/models"
	"gorm.io/gorm"
)

// CheckDeactivated is a middleware that blocks deactivated users from accessing protected routes
//
// This middleware should be applied to routes that should NOT be accessible by deactivated users.
// Deactivated users can still:
// - Login (to restore their account)
// - Refresh tokens
// - Access /api/account/recovery-info
// - Access /api/account/restore
//
// All other protected routes (posts, likes, follows, marketplace, payments, etc.) should be blocked.
//
// Returns:
//   - 423 Locked if account is deactivated
//   - Continues to next handler if account is active
func CheckDeactivated(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		// Get userID from context (set by JWTMiddleware)
		userIDValue := c.Locals("userID")
		if userIDValue == nil {
			// No userID in context - this shouldn't happen after JWT middleware
			log.Printf("[CheckDeactivated] Warning: No userID in context")
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"error": "Unauthorized",
			})
		}

		// Safe UUID conversion (handle both string and uuid.UUID types)
		var userID uuid.UUID
		var err error

		switch v := userIDValue.(type) {
		case uuid.UUID:
			userID = v
		case string:
			userID, err = uuid.Parse(v)
			if err != nil {
				log.Printf("[CheckDeactivated] Error: Invalid UUID format: %v", err)
				return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
					"error": "Invalid user ID",
				})
			}
		default:
			log.Printf("[CheckDeactivated] Error: Unexpected userID type: %T", v)
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"error": "Invalid user ID type",
			})
		}

		// Query user to check deactivation status
		var user models.User
		if err := db.Select("id, deactivated_at").First(&user, "id = ?", userID).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				// User not found - shouldn't happen with valid JWT, but handle gracefully
				log.Printf("[CheckDeactivated] Warning: User not found: %s", userID)
				return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
					"error": "User not found",
				})
			}

			// Database error
			log.Printf("[CheckDeactivated] Error: Database error checking user %s: %v", userID, err)
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"error": "Internal server error",
			})
		}

		// Check if account is deactivated
		if user.DeactivatedAt != nil {
			log.Printf("[CheckDeactivated] Account deactivated: %s", userID)
			return c.Status(fiber.StatusLocked).JSON(fiber.Map{
				"error":              "Account is deactivated",
				"code":               "ACCOUNT_DEACTIVATED",
				"recovery_available": true,
				"message":            "Your account is deactivated. You can restore it within 30 days by visiting Settings > Security > Account Recovery.",
			})
		}

		// Account is active - continue to next handler
		return c.Next()
	}
}
