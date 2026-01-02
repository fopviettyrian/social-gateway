package api

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"custom-backend/internal/cache"
	"custom-backend/internal/models"
	"custom-backend/internal/services"
	"custom-backend/pkg/email"
	"gorm.io/gorm"
)

// AccountHandler handles account lifecycle operations
type AccountHandler struct {
	db             *gorm.DB
	cache          *cache.Cache
	accountService *services.AccountService
	emailClient    email.EmailClient
}

// NewAccountHandler creates a new account handler
func NewAccountHandler(db *gorm.DB, cache *cache.Cache, emailClient email.EmailClient) *AccountHandler {
	return &AccountHandler{
		db:             db,
		cache:          cache,
		accountService: services.NewAccountService(db, cache),
		emailClient:    emailClient,
	}
}

// DeactivateAccount deactivates user account with 30-day recovery period
//
// POST /api/account/deactivate
// Body: { "reason": "optional reason for deactivation" }
//
// NEW BEHAVIOR:
// 1. Marks the account as deactivated
// 2. Schedules deletion for 30 days from now
// 3. Generates device_notice_token for login banner
// 4. Sends email warning (works with Mailpit in dev)
// 5. User can SIMPLY LOGIN to auto-restore (no email token needed)
//
// Response:
//
//	{
//	  "message": "Account deactivated successfully",
//	  "deletion_date": "2024-02-15T10:30:00Z",
//	  "days_until_deletion": 30,
//	  "device_notice_token": "...token for localStorage..."
//	}
func (h *AccountHandler) DeactivateAccount(c *fiber.Ctx) error {
	// Get user from context (set by auth middleware)
	userIDRaw := c.Locals("userID")
	if userIDRaw == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// CRITICAL FIX: Handle both uuid.UUID and string types
	// Different JWT middlewares set different types
	var userID uuid.UUID
	switch v := userIDRaw.(type) {
	case uuid.UUID:
		userID = v
	case string:
		parsed, err := uuid.Parse(v)
		if err != nil {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"error": "Invalid user ID format",
			})
		}
		userID = parsed
	default:
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// Parse request body (optional reason)
	var req struct {
		Reason string `json:"reason"`
	}
	// Body is optional, so we don't fail if parsing errors
	c.BodyParser(&req)

	// Deactivate the account (pass emailClient for warning email)
	response, err := h.accountService.DeactivateAccount(userID, req.Reason, h.emailClient)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": err.Error(),
		})
	}

	return c.JSON(fiber.Map{
		"message":             "Account deactivated successfully. You have 30 days to restore your account by simply logging in.",
		"deletion_date":       response.DeletionDate,
		"days_until_deletion": response.DaysUntilDeletion,
		"device_notice_token": response.DeviceNoticeToken, // For frontend localStorage
	})
}

// RestoreAccount restores a deactivated account during recovery period
//
// POST /api/account/restore
//
// This endpoint:
// 1. Checks if account is deactivated
// 2. Verifies recovery period hasn't expired (30 days)
// 3. Restores the account if within recovery period
//
// Response:
//
//	{
//	  "message": "Account restored successfully"
//	}
func (h *AccountHandler) RestoreAccount(c *fiber.Ctx) error {
	// Get user from context
	userIDRaw := c.Locals("userID")
	if userIDRaw == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// CRITICAL FIX: Handle both uuid.UUID and string types
	var userID uuid.UUID
	switch v := userIDRaw.(type) {
	case uuid.UUID:
		userID = v
	case string:
		parsed, err := uuid.Parse(v)
		if err != nil {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"error": "Invalid user ID format",
			})
		}
		userID = parsed
	default:
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// Restore the account
	if err := h.accountService.RestoreAccount(userID); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": err.Error(),
		})
	}

	return c.JSON(fiber.Map{
		"message": "Account restored successfully. Welcome back!",
	})
}

// GetRecoveryInfo returns information about account recovery status
//
// GET /api/account/recovery-info
//
// This endpoint returns:
// - Whether account is deactivated
// - When it was deactivated
// - When it will be permanently deleted
// - Days remaining in recovery period
//
// Response:
//
//	{
//	  "is_deactivated": true,
//	  "deactivated_at": "2024-01-15T10:30:00Z",
//	  "deletion_scheduled_at": "2024-02-15T10:30:00Z",
//	  "days_remaining": 25
//	}
func (h *AccountHandler) GetRecoveryInfo(c *fiber.Ctx) error {
	// Get user from context
	userIDRaw := c.Locals("userID")
	if userIDRaw == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// CRITICAL FIX: Handle both uuid.UUID and string types
	var userID uuid.UUID
	switch v := userIDRaw.(type) {
	case uuid.UUID:
		userID = v
	case string:
		parsed, err := uuid.Parse(v)
		if err != nil {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"error": "Invalid user ID format",
			})
		}
		userID = parsed
	default:
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// Check if account is deactivated
	isDeactivated, _, err := h.accountService.IsAccountDeactivated(userID)
	if err != nil {
		// ✅ Distinguish between "record not found" vs "real DB error"
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// User not found - this shouldn't happen if JWT is valid, but treat as not deactivated
			log.Printf("[GetRecoveryInfo] User not found: %s (should not happen with valid JWT)", userID)
			return c.JSON(fiber.Map{
				"is_deactivated": false,
			})
		}
		
		// ⚠️ Real DB/schema error - log as ERROR but still return 200 OK
		log.Printf("[ERROR] [GetRecoveryInfo] Database error checking deactivation status for user %s: %v", userID, err)
		return c.JSON(fiber.Map{
			"is_deactivated": false,
			"warning_code":   "RECOVERY_CHECK_UNAVAILABLE",
			"message":        "Recovery status temporarily unavailable",
		})
	}

	// If not deactivated, return simple response
	if !isDeactivated {
		return c.JSON(fiber.Map{
			"is_deactivated": false,
		})
	}

	// Get detailed recovery info
	deactivatedAt, deletionScheduledAt, daysRemaining, err := h.accountService.GetAccountRecoveryInfo(userID)
	if err != nil {
		// ⚠️ Account IS deactivated but can't get details
		// Log error and return minimal info
		log.Printf("[ERROR] [GetRecoveryInfo] Cannot get recovery details for deactivated user %s: %v", userID, err)
		return c.JSON(fiber.Map{
			"is_deactivated": true,
			"warning_code":   "RECOVERY_INFO_UNAVAILABLE",
			"message":        "Account is deactivated. Contact support for details.",
		})
	}

	return c.JSON(fiber.Map{
		"is_deactivated":        true,
		"deactivated_at":        deactivatedAt,
		"deletion_scheduled_at": deletionScheduledAt,
		"days_remaining":        daysRemaining,
		"message":               fmt.Sprintf("You have %d days to restore your account before permanent deletion.", daysRemaining),
	})
}

// RequestRestore initiates email-based passwordless account restore
//
// POST /api/account/restore/request
// NO AUTH REQUIRED
// Body: { "email": "user@example.com" }
//
// SECURITY FEATURES:
// - Anti-enumeration: Always returns 200 success (never reveals if email exists)
// - Rate limiting: 3 requests per 15 minutes per email
// - 32-byte cryptographically secure token
// - SHA-256 hashed storage
// - 15-minute expiry
//
// Response (ALWAYS 200):
//
//	{
//	  "message": "If your email is associated with a deactivated account, we sent a restore link."
//	}
func (h *AccountHandler) RequestRestore(c *fiber.Ctx) error {
	var req struct {
		Email string `json:"email"`
	}

	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request format",
		})
	}

	// Validate email format (basic check)
	if req.Email == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Email is required",
		})
	}

	// Call service (always returns nil for anti-enumeration)
	if err := h.accountService.RequestAccountRestore(req.Email, h.emailClient); err != nil {
		// This should only happen for system errors (not user errors)
		log.Printf("[ERROR] RequestRestore system error: %v", err)
		// Still return success to prevent enumeration
	}

	// ALWAYS return success message (anti-enumeration)
	return c.JSON(fiber.Map{
		"message": "If your email is associated with a deactivated account, we sent a restore link. Please check your inbox.",
	})
}

// ConfirmRestore completes account restore using emailed token
//
// POST /api/account/restore/confirm
// NO AUTH REQUIRED
// Body: { "token": "...", "new_password": "..." }
//
// SECURITY FEATURES:
// - Token hash validation (SHA-256)
// - Expiry check (15 minutes)
// - One-time use enforcement
// - Bcrypt password hashing
// - Session revocation
// - Clears deactivation status
//
// Response on success:
//
//	{
//	  "message": "Account restored successfully. You can now log in."
//	}
//
// Response on error:
//
//	{
//	  "error": "Invalid or expired restore token"
//	}
func (h *AccountHandler) ConfirmRestore(c *fiber.Ctx) error {
	var req struct {
		Token       string `json:"token"`
		NewPassword string `json:"new_password"`
	}

	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request format",
		})
	}

	// Validate inputs
	if req.Token == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Token is required",
		})
	}

	if req.NewPassword == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "New password is required",
		})
	}

	// Call service to confirm restore
	if err := h.accountService.ConfirmAccountRestore(req.Token, req.NewPassword); err != nil {
		// Don't leak specific errors (e.g., "token used" vs "expired")
		// Return generic error message
		log.Printf("[WARN] ConfirmRestore failed: %v", err)
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid or expired restore token. Please request a new one.",
		})
	}

	return c.JSON(fiber.Map{
		"message": "Account restored successfully! You can now log in with your new password.",
	})
}

// GetDeactivationNotice returns info for login banner
//
// GET /api/account/deactivation-notice
// PUBLIC - No auth required
// Header: X-Device-Notice: <token>
//
// SECURITY FEATURES:
// - Token hash validation (SHA-256)
// - No email/user info leak (anti-enumeration)
// - Expiry check
// - Only returns data if account is still deactivated
//
// Response when active:
//
//	{
//	  "active": true,
//	  "days_remaining": 25,
//	  "deletion_scheduled_at": "2024-02-15T10:30:00Z"
//	}
//
// Response when inactive/expired:
//
//	{
//	  "active": false
//	}
func (h *AccountHandler) GetDeactivationNotice(c *fiber.Ctx) error {
	// Get device notice token from header
	token := c.Get("X-Device-Notice")
	if token == "" {
		return c.JSON(fiber.Map{"active": false})
	}

	// Hash token to compare with stored hash
	hash := sha256.Sum256([]byte(token))
	tokenHash := base64.StdEncoding.EncodeToString(hash[:])

	// Find user by token hash (without revealing if user exists)
	var user models.User
	err := h.db.Where("device_notice_token_hash = ?", tokenHash).First(&user).Error
	if err != nil {
		// Token not found or DB error - return inactive
		if err != gorm.ErrRecordNotFound {
			log.Printf("[WARN] GetDeactivationNotice DB error: %v", err)
		}
		return c.JSON(fiber.Map{"active": false})
	}

	// Check if token is expired
	if user.DeviceNoticeExpiresAt == nil || time.Now().After(*user.DeviceNoticeExpiresAt) {
		return c.JSON(fiber.Map{"active": false})
	}

	// Check if account is still deactivated
	if user.DeactivatedAt == nil {
		// Account was restored - token no longer valid
		return c.JSON(fiber.Map{"active": false})
	}

	// Check if deletion is still scheduled
	if user.DeletionScheduledAt == nil {
		return c.JSON(fiber.Map{"active": false})
	}

	// Calculate days remaining
	daysRemaining := int(time.Until(*user.DeletionScheduledAt).Hours() / 24)
	if daysRemaining < 0 {
		daysRemaining = 0
	}

	// Return active banner info
	return c.JSON(fiber.Map{
		"active":               true,
		"days_remaining":       daysRemaining,
		"deletion_scheduled_at": user.DeletionScheduledAt,
	})
}
