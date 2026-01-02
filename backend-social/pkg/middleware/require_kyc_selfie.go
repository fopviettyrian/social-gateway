package middleware

import (
	"log"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// RequireKYCSelfie middleware blocks access to Pro features for users who haven't completed KYC selfie verification
// This enforces that users must complete Step 1: Identity + Selfie before accessing:
// - Marketplace seller features (create products, payouts)
// - Livestreaming + monetization
// - Paid/premium content publishing
// - Banking/advisor/analyst features
func RequireKYCSelfie(db *gorm.DB) fiber.Handler {
	return func(c *fiber.Ctx) error {
		// Get userID from context (set by JWT middleware)
		userIDInterface := c.Locals("userID")
		if userIDInterface == nil {
			log.Printf("[KYC_GUARD] ⚠️  No userID in context for path=%s", c.Path())
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"error": "Unauthorized",
			})
		}

		// Handle both uuid.UUID and string types safely (different middleware may set different types)
		var userID uuid.UUID
		switch v := userIDInterface.(type) {
		case uuid.UUID:
			userID = v
		case string:
			parsed, err := uuid.Parse(v)
			if err != nil {
				log.Printf("[KYC_GUARD] ❌ Invalid user ID format: %v", err)
				return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
					"error": "Invalid user ID",
				})
			}
			userID = parsed
		default:
			log.Printf("[KYC_GUARD] ❌ Unexpected userID type: %T", v)
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
				"error": "Invalid user ID type",
			})
		}

		// Check KYC status (only select needed field for performance)
		var user struct {
			IsVerifiedSeller   bool
			VerificationStatus *string
		}

		if err := db.Select("is_verified_seller", "verification_status").
			First(&user, "id = ?", userID).Error; err != nil {
			log.Printf("[KYC_GUARD] ❌ DB error for user=%s: %v", userID, err)
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"error": "Failed to check verification status",
			})
		}

		// GATE: Block if not verified
		if !user.IsVerifiedSeller {
			status := "none"
			if user.VerificationStatus != nil {
				status = *user.VerificationStatus
			}

			log.Printf("[KYC_GUARD] 🚫 blocked user=%s path=%s method=%s reason=SELFIE_REQUIRED status=%s",
				userID, c.Path(), c.Method(), status)

			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
				"error":         "KYC selfie verification required",
				"code":          "KYC_SELFIE_REQUIRED",
				"kyc_required":  true,
				"required_step": "identity_selfie",
				"message":       "You must complete identity verification (including selfie) to access this feature",
			})
		}

		// User is verified - allow access
		log.Printf("[KYC_GUARD] ✅ allowed user=%s path=%s method=%s", userID, c.Path(), c.Method())
		return c.Next()
	}
}
