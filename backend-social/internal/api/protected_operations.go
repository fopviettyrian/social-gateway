package api

import (
	"custom-backend/configs"
	"custom-backend/internal/cache"
	"custom-backend/internal/database"
	"custom-backend/internal/models"
	"custom-backend/internal/services"
	"custom-backend/pkg/email"
	"custom-backend/pkg/utils"
	"log"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// ProtectedOperationsHandler handles operations that require TOTP verification
type ProtectedOperationsHandler struct {
	db          *database.Database
	cache       *cache.Cache
	config      *configs.Config
	emailClient email.EmailClient
}

func NewProtectedOperationsHandler(db *database.Database, cache *cache.Cache, config *configs.Config, emailClient email.EmailClient) *ProtectedOperationsHandler {
	return &ProtectedOperationsHandler{
		db:          db,
		cache:       cache,
		config:      config,
		emailClient: emailClient,
	}
}

// ChangePassword handles password change with TOTP verification
// POST /api/auth/password/change
// Requires: X-TOTP-Code header if user has TOTP enabled
func (h *ProtectedOperationsHandler) ChangePassword(c *fiber.Ctx) error {
	type ChangePasswordRequest struct {
		CurrentPassword string `json:"current_password" validate:"required"`
		NewPassword     string `json:"new_password" validate:"required,min=8"`
	}

	var req ChangePasswordRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Get user from context (set by auth middleware)
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// Get user
	var user models.User
	if err := h.db.DB.First(&user, "id = ?", userID).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{
			"error": "User not found",
		})
	}

	// Verify current password
	if !utils.CheckPassword(req.CurrentPassword, user.Password) {
		return c.Status(401).JSON(fiber.Map{
			"error": "Current password is incorrect",
		})
	}

	// Validate new password strength
	if valid, msg := utils.ValidatePassword(req.NewPassword); !valid {
		return c.Status(400).JSON(fiber.Map{
			"error": msg,
		})
	}

	// Check if new password is same as current
	if req.CurrentPassword == req.NewPassword {
		return c.Status(400).JSON(fiber.Map{
			"error": "New password must be different from current password",
		})
	}

	// Hash new password
	hashedPassword, err := utils.HashPassword(req.NewPassword)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to process password",
		})
	}

	// Update password
	if err := h.db.DB.Model(&user).Update("password", hashedPassword).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to update password",
		})
	}

	// SECURITY: Revoke all sessions except current one
	// This forces logout on all other devices for security
	sessionService := services.NewSessionService(h.db.DB, h.cache)

	// Get current session ID from JWT context
	currentSessionID := c.Locals("sessionID")
	if currentSessionID != nil {
		// Handle both uuid.UUID and string types (middleware sets different types based on JWT algorithm)
		var sessionUUID uuid.UUID
		switch v := currentSessionID.(type) {
		case uuid.UUID:
			sessionUUID = v
		case string:
			if parsed, parseErr := uuid.Parse(v); parseErr == nil {
				sessionUUID = parsed
			} else {
				// Fallback: revoke all if can't parse
				sessionService.RevokeAllSessions(user.ID)
				return c.JSON(fiber.Map{
					"message": "Password changed successfully. All other devices have been logged out.",
				})
			}
		default:
			// Unexpected type - revoke all sessions
			sessionService.RevokeAllSessions(user.ID)
			return c.JSON(fiber.Map{
				"message": "Password changed successfully. All other devices have been logged out.",
			})
		}
		
		// Revoke all OTHER sessions
		sessionService.RevokeAllSessionsExceptCurrent(user.ID, sessionUUID)
	} else {
		// No session ID in context - revoke all sessions
		sessionService.RevokeAllSessions(user.ID)
	}

	return c.JSON(fiber.Map{
		"message": "Password changed successfully. All other devices have been logged out.",
	})
}

// RequestEmailChange initiates email change process (Step 1 of 2)
// POST /api/users/email/change/request
// Validates TOTP (if enabled) or password, sends verification emails
func (h *ProtectedOperationsHandler) RequestEmailChange(c *fiber.Ctx) error {
	type RequestEmailChangeRequest struct {
		NewEmail        string `json:"new_email" validate:"required,email"`
		CurrentPassword string `json:"current_password"` // Required if TOTP not enabled
		TOTPCode        string `json:"totp_code"`        // Fallback from body (prefer header)
	}

	var req RequestEmailChangeRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Get user from context
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// Get user
	var user models.User
	if err := h.db.DB.First(&user, "id = ?", userID).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{
			"error": "User not found",
		})
	}

	// Validate email format
	if !utils.ValidateEmail(req.NewEmail) {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid email format",
		})
	}

	// Check if email is same as current
	if req.NewEmail == user.Email {
		return c.Status(400).JSON(fiber.Map{
			"error": "New email must be different from current email",
		})
	}

	// Check if email is already taken
	var existingUser models.User
	if err := h.db.DB.Where("email = ? AND id != ?", req.NewEmail, userID).First(&existingUser).Error; err == nil {
		return c.Status(409).JSON(fiber.Map{
			"error": "Email is already taken",
		})
	}

	// CRITICAL: Validate TOTP or Password based on user.TOTPEnabled
	if user.TOTPEnabled {
		// TOTP is enabled - require TOTP code
		totpCode := c.Get("X-TOTP-Code")
		if totpCode == "" {
			totpCode = req.TOTPCode // Fallback to body
		}
		
		if totpCode == "" {
			return c.Status(403).JSON(fiber.Map{
				"error":         "TOTP code required",
				"requires_totp": true,
			})
		}

		// Verify TOTP code
		securityService := services.NewSecurityService(h.db.DB, h.cache)
		valid, err := securityService.VerifyTOTPCode(user.ID, totpCode)
		if err != nil || !valid {
			return c.Status(403).JSON(fiber.Map{
				"error":         "Invalid TOTP code",
				"requires_totp": true,
			})
		}
	} else {
		// TOTP not enabled - require password
		if req.CurrentPassword == "" {
			return c.Status(400).JSON(fiber.Map{
				"error": "Password is required",
			})
		}

		// Verify password
		if !utils.CheckPassword(req.CurrentPassword, user.Password) {
			return c.Status(401).JSON(fiber.Map{
				"error": "Password is incorrect",
			})
		}
	}

	// Generate verification code for email change
	securityService := services.NewSecurityService(h.db.DB, h.cache)
	
	// Use custom type for email change
	codeRecord, err := securityService.GenerateVerificationCode(
		user.ID,
		"email_change", // Custom type
		models.VerificationMethodEmail,
	)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to generate verification code",
		})
	}

	// Send verification email to NEW email address
	if h.emailClient != nil {
		if err := h.emailClient.SendEmailChangeVerificationEmail(req.NewEmail, codeRecord.Code); err != nil {
			// Log error but don't fail the request
			c.Locals("email_send_error", err.Error())
		}

		// Send notification email to OLD email address
		if err := h.emailClient.SendEmailChangeNotificationEmail(user.Email, user.Email, req.NewEmail); err != nil {
			// Log error but don't fail
			c.Locals("notification_email_error", err.Error())
		}
	}

	// Store pending email change in context (for logging/debugging)
	// In production, this could be stored in Redis or a separate table
	
	return c.JSON(fiber.Map{
		"message":   "Verification code sent to new email address. Please check your email.",
		"new_email": req.NewEmail,
		// DO NOT include code in response for security
	})
}

// ConfirmEmailChange completes email change process (Step 2 of 2)
// POST /api/users/email/change/confirm
// Verifies code and updates email
func (h *ProtectedOperationsHandler) ConfirmEmailChange(c *fiber.Ctx) error {
	type ConfirmEmailChangeRequest struct {
		NewEmail string `json:"new_email" validate:"required,email"`
		Code     string `json:"code" validate:"required"`
	}

	var req ConfirmEmailChangeRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Get user from context
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// Get user
	var user models.User
	if err := h.db.DB.First(&user, "id = ?", userID).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{
			"error": "User not found",
		})
	}

	// Verify the code
	securityService := services.NewSecurityService(h.db.DB, h.cache)
	_, err := securityService.VerifyCode(user.ID, req.Code, "email_change")
	if err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid or expired verification code",
		})
	}

	// Check if new email is still available
	var existingUser models.User
	if err := h.db.DB.Where("email = ? AND id != ?", req.NewEmail, userID).First(&existingUser).Error; err == nil {
		return c.Status(409).JSON(fiber.Map{
			"error": "Email is already taken",
		})
	}

	// Update email - auto-verify since user confirmed code sent to new email
	// SECURITY: User already proved ownership by confirming code sent to NEW email
	// This IS the email verification process - no separate verification needed
	updates := map[string]interface{}{
		"email":             req.NewEmail,
		"is_email_verified": true, // ✅ Auto-verified after code confirmation
	}

	if err := h.db.DB.Model(&user).Updates(updates).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to update email",
		})
	}

	// SECURITY: Revoke all existing sessions after email change
	// This forces user to re-login with new email
	log.Printf("🔒 [EMAIL_CHANGE] Revoking all sessions for user %s (old email: %s, new email: %s)", user.ID, user.Email, req.NewEmail)
	revokeResult := h.db.DB.Model(&models.Session{}).
		Where("user_id = ?", user.ID).
		Updates(map[string]interface{}{
			"is_revoked": true,
			"is_active":  false,
		})
	
	if revokeResult.Error != nil {
		log.Printf("⚠️ [EMAIL_CHANGE] Failed to revoke sessions: %v", revokeResult.Error)
	} else {
		log.Printf("✅ [EMAIL_CHANGE] Revoked %d sessions", revokeResult.RowsAffected)
	}

	return c.JSON(fiber.Map{
		"message":         "Email changed successfully. Please verify your new email address and login again.",
		"email":           req.NewEmail,
		"sessions_revoked": true, // Signal to frontend to logout
	})
}

// ChangeEmail handles email change with TOTP verification (LEGACY - kept for backward compatibility)
// POST /api/user/email/change
// Requires: X-TOTP-Code header if user has TOTP enabled
// DEPRECATED: Use RequestEmailChange + ConfirmEmailChange instead
func (h *ProtectedOperationsHandler) ChangeEmail(c *fiber.Ctx) error {
	type ChangeEmailRequest struct {
		NewEmail        string `json:"new_email" validate:"required,email"`
		CurrentPassword string `json:"current_password" validate:"required"`
	}

	var req ChangeEmailRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Get user from context
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// Get user
	var user models.User
	if err := h.db.DB.First(&user, "id = ?", userID).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{
			"error": "User not found",
		})
	}

	// Verify password
	if !utils.CheckPassword(req.CurrentPassword, user.Password) {
		return c.Status(401).JSON(fiber.Map{
			"error": "Password is incorrect",
		})
	}

	// Validate email format
	if !utils.ValidateEmail(req.NewEmail) {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid email format",
		})
	}

	// Check if email is same as current
	if req.NewEmail == user.Email {
		return c.Status(400).JSON(fiber.Map{
			"error": "New email must be different from current email",
		})
	}

	// Check if email is already taken
	var existingUser models.User
	if err := h.db.DB.Where("email = ? AND id != ?", req.NewEmail, userID).First(&existingUser).Error; err == nil {
		return c.Status(409).JSON(fiber.Map{
			"error": "Email is already taken",
		})
	}

	// Update email and mark as unverified
	updates := map[string]interface{}{
		"email":             req.NewEmail,
		"is_email_verified": false,
	}

	if err := h.db.DB.Model(&user).Updates(updates).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to update email",
		})
	}

	// Generate verification code for new email
	securityService := services.NewSecurityService(h.db.DB, h.cache)
	code, err := securityService.GenerateVerificationCode(
		user.ID,
		models.VerificationTypeEmail,
		models.VerificationMethodEmail,
	)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to generate verification code",
		})
	}

	// TODO: Send verification email to new address
	// For now, include in response (remove in production!)
	return c.JSON(fiber.Map{
		"message":    "Email changed successfully. Please verify your new email.",
		"new_email":  req.NewEmail,
		"debug_code": code.Code, // REMOVE IN PRODUCTION
	})
}

// ChangePhone handles phone change with TOTP verification
// POST /api/user/phone/change
// Requires: X-TOTP-Code header if user has TOTP enabled
func (h *ProtectedOperationsHandler) ChangePhone(c *fiber.Ctx) error {
	type ChangePhoneRequest struct {
		NewPhone        string `json:"new_phone" validate:"required"`
		CurrentPassword string `json:"current_password" validate:"required"`
	}

	var req ChangePhoneRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Get user from context
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// Get user
	var user models.User
	if err := h.db.DB.First(&user, "id = ?", userID).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{
			"error": "User not found",
		})
	}

	// Verify password
	if !utils.CheckPassword(req.CurrentPassword, user.Password) {
		return c.Status(401).JSON(fiber.Map{
			"error": "Password is incorrect",
		})
	}

	// Validate phone format
	if valid, msg := utils.ValidatePhone(req.NewPhone); !valid {
		return c.Status(400).JSON(fiber.Map{
			"error": msg,
		})
	}

	// Check if phone is same as current
	if req.NewPhone == user.Phone {
		return c.Status(400).JSON(fiber.Map{
			"error": "New phone must be different from current phone",
		})
	}

	// Check if phone is already taken
	var existingUser models.User
	if err := h.db.DB.Where("phone = ? AND id != ?", req.NewPhone, userID).First(&existingUser).Error; err == nil {
		return c.Status(409).JSON(fiber.Map{
			"error": "Phone number is already taken",
		})
	}

	// Update phone and mark as unverified
	updates := map[string]interface{}{
		"phone":             req.NewPhone,
		"is_phone_verified": false,
	}

	if err := h.db.DB.Model(&user).Updates(updates).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to update phone",
		})
	}

	// Generate verification code for new phone
	securityService := services.NewSecurityService(h.db.DB, h.cache)
	code, err := securityService.GenerateVerificationCode(
		user.ID,
		models.VerificationTypePhone,
		models.VerificationMethodSMS,
	)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to generate verification code",
		})
	}

	// TODO: Send verification SMS to new phone
	// For now, include in response (remove in production!)
	return c.JSON(fiber.Map{
		"message":    "Phone changed successfully. Please verify your new phone number.",
		"new_phone":  req.NewPhone,
		"debug_code": code.Code, // REMOVE IN PRODUCTION
	})
}
