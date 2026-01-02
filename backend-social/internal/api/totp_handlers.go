package api

import (
	"encoding/json"
	"fmt"

	"custom-backend/internal/cache"
	"custom-backend/internal/models"
	"custom-backend/internal/services"
	"custom-backend/pkg/utils"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// TOTPHandler handles TOTP 2FA operations
type TOTPHandler struct {
	db          *gorm.DB
	cache       *cache.Cache
	totpService *services.TOTPService
}

// NewTOTPHandler creates a new TOTP handler
func NewTOTPHandler(db *gorm.DB, cache *cache.Cache) *TOTPHandler {
	return &TOTPHandler{
		db:          db,
		cache:       cache,
		totpService: services.NewTOTPService(db, cache),
	}
}

// GenerateTOTPSecret generates a new TOTP secret and QR code for the user
//
// POST /api/totp/generate
//
// This endpoint:
// 1. Checks if TOTP is already enabled (returns error if yes)
// 2. Generates a new TOTP secret and QR code
// 3. Returns the secret (for manual entry) and QR code (base64 image)
// 4. Does NOT enable TOTP yet - user must verify first
//
// Response:
//
//	{
//	  "secret": "JBSWY3DPEHPK3PXP",
//	  "formatted_secret": "JBSW Y3DP EHPK 3PXP",
//	  "qr_code": "data:image/png;base64,iVBORw0KG...",
//	  "backup_codes": ["ABCD-1234-56", "EFGH-5678-90", ...]
//	}
func (h *TOTPHandler) GenerateTOTPSecret(c *fiber.Ctx) error {
	// Get user from context (set by auth middleware)
	userIDVal := c.Locals("userID")
	if userIDVal == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	userID, ok := userIDVal.(uuid.UUID)
	if !ok {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid user ID format",
		})
	}

	// Get user email for TOTP account name
	var user models.User
	if err := h.db.First(&user, "id = ?", userID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "User not found",
		})
	}

	// Generate TOTP secret and QR code
	secret, qrCode, err := h.totpService.GenerateTOTPSecret(userID, user.Email, "TyrianTrade")
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": err.Error(),
		})
	}

	// Generate backup codes
	backupCodes, err := utils.GenerateBackupCodes(8)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to generate backup codes",
		})
	}

	// Format secret for display
	formattedSecret := utils.FormatTOTPSecret(secret)

	// Store the secret and backup codes temporarily in cache (30 minutes)
	// They will be permanently saved when user verifies and enables TOTP
	cacheKey := fmt.Sprintf("totp_setup:%s", userID.String())
	setupData := map[string]interface{}{
		"secret":       secret,
		"backup_codes": backupCodes,
	}
	setupDataJSON, _ := json.Marshal(setupData)

	// Store in cache with 30 minute expiry
	if h.cache != nil {
		h.cache.Set(cacheKey, string(setupDataJSON), 30*60)
	}

	// FALLBACK: Also store in database temporarily (will be cleared after enable)
	// This ensures setup works even if Redis fails
	h.db.Table("users").Where("id = ?", userID).Updates(map[string]interface{}{
		"totp_secret": secret, // Temporary storage - will be encrypted on enable
	})

	return c.JSON(fiber.Map{
		"secret":           secret,
		"formatted_secret": formattedSecret,
		"qr_code":          qrCode,
		"backup_codes":     backupCodes,
	})
}

// VerifyAndEnableTOTP verifies a TOTP code and enables 2FA
//
// POST /api/totp/enable
// Body: { "code": "123456" }
//
// This endpoint:
// 1. Retrieves the temporary TOTP secret from cache
// 2. Verifies the provided code against the secret
// 3. If valid, enables TOTP and saves encrypted secret to database
// 4. Clears the temporary cache
//
// Response:
//
//	{
//	  "message": "TOTP 2FA enabled successfully"
//	}
func (h *TOTPHandler) VerifyAndEnableTOTP(c *fiber.Ctx) error {
	// Get user from context
	userIDVal := c.Locals("userID")
	if userIDVal == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	userID, ok := userIDVal.(uuid.UUID)
	if !ok {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid user ID format",
		})
	}

	// Parse request body
	var req struct {
		Code string `json:"code"`
	}
	if err := c.BodyParser(&req); err != nil {
		fmt.Printf("❌ [TOTP_ENABLE] Failed to parse request body: %v\n", err)
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	fmt.Printf("🔐 [TOTP_ENABLE] Received code: '%s' (length: %d)\n", req.Code, len(req.Code))

	if req.Code == "" {
		fmt.Printf("❌ [TOTP_ENABLE] Code is empty for user: %s\n", userID)
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "TOTP code is required",
		})
	}

	// Try to get temporary secret from cache first
	var secret string
	cacheKey := fmt.Sprintf("totp_setup:%s", userID.String())

	fmt.Printf("🔍 [TOTP_ENABLE] Looking for secret in cache: %s\n", cacheKey)

	if h.cache != nil {
		if setupDataJSON, exists := h.cache.Get(cacheKey); exists {
			fmt.Printf("✅ [TOTP_ENABLE] Found secret in cache\n")
			// Parse JSON data from cache
			var setupData map[string]interface{}
			if err := json.Unmarshal([]byte(setupDataJSON), &setupData); err == nil {
				if sec, ok := setupData["secret"].(string); ok {
					secret = sec
					fmt.Printf("✅ [TOTP_ENABLE] Extracted secret from cache: %s...\n", secret[:8])
				}
			}
		} else {
			fmt.Printf("⚠️  [TOTP_ENABLE] Secret NOT found in cache, trying database fallback\n")
		}
	} else {
		fmt.Printf("❌ [TOTP_ENABLE] Cache is nil!\n")
	}

	// FALLBACK: If cache is empty or failed, try getting from database
	if secret == "" {
		fmt.Printf("🔍 [TOTP_ENABLE] Checking database for temporary secret\n")
		var user models.User
		if err := h.db.First(&user, "id = ?", userID).Error; err != nil {
			fmt.Printf("❌ [TOTP_ENABLE] User not found in database: %v\n", err)
			return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
				"error": "User not found",
			})
		}

		// Check if there's a temporary secret in DB (from generate step)
		if user.TOTPSecret == "" {
			fmt.Printf("❌ [TOTP_ENABLE] No TOTP secret in database for user %s\n", userID)
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"error": "No TOTP setup found. Please generate a new secret first.",
			})
		}

		// Use the unencrypted secret from DB (it will be encrypted when we call EnableTOTP)
		secret = user.TOTPSecret
		fmt.Printf("✅ [TOTP_ENABLE] Found secret in database: %s...\n", secret[:8])
	}

	// Verify the TOTP code
	fmt.Printf("🔐 [TOTP_ENABLE] Validating TOTP code against secret\n")
	if !utils.ValidateTOTPCode(req.Code, secret) {
		fmt.Printf("❌ [TOTP_ENABLE] Invalid TOTP code for user %s\n", userID)
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid TOTP code. Please try again.",
		})
	}

	fmt.Printf("✅ [TOTP_ENABLE] TOTP code validated successfully\n")

	// Enable TOTP (this will encrypt and save the secret)
	fmt.Printf("🔐 [TOTP_ENABLE] Calling totpService.EnableTOTP\n")
	if err := h.totpService.EnableTOTP(userID, secret); err != nil {
		fmt.Printf("❌ [TOTP_ENABLE] EnableTOTP failed: %v\n", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": fmt.Sprintf("Failed to enable TOTP: %v", err),
		})
	}

	fmt.Printf("✅ [TOTP_ENABLE] TOTP enabled successfully for user %s\n", userID)

	// Save hashed backup codes to database
	var backupCodes []string
	cacheEmpty := false
	
	// Try to get backup codes from cache first
	if h.cache != nil {
		if setupDataJSON, exists := h.cache.Get(cacheKey); exists {
			var setupData map[string]interface{}
			if err := json.Unmarshal([]byte(setupDataJSON), &setupData); err == nil {
				if codes, ok := setupData["backup_codes"].([]interface{}); ok {
					for _, code := range codes {
						if codeStr, ok := code.(string); ok {
							backupCodes = append(backupCodes, codeStr)
						}
					}
					fmt.Printf("✅ [TOTP_ENABLE] Found %d backup codes in cache\n", len(backupCodes))
				}
			}
		} else {
			cacheEmpty = true
			fmt.Printf("⚠️  [TOTP_ENABLE] Cache is empty! Backend may have restarted.\n")
		}
	}

	// CRITICAL FIX: If cache is empty (backend restarted), generate NEW backup codes
	if len(backupCodes) == 0 {
		fmt.Printf("🔄 [TOTP_ENABLE] Generating NEW backup codes (cache was empty)\n")
		newCodes, err := utils.GenerateBackupCodes(8)
		if err != nil {
			fmt.Printf("❌ [TOTP_ENABLE] Failed to generate backup codes: %v\n", err)
		} else {
			backupCodes = newCodes
			fmt.Printf("✅ [TOTP_ENABLE] Generated %d new backup codes\n", len(backupCodes))
		}
	}

	// Save backup codes to database
	if len(backupCodes) > 0 {
		fmt.Printf("💾 [TOTP_ENABLE] Saving %d backup codes to database\n", len(backupCodes))
		for _, code := range backupCodes {
			// 🔥 CRITICAL FIX: Normalize BEFORE hashing (same as login verification)
			// Remove hyphens and uppercase to match ValidateBackupCode normalization
			normalizedCode, err := utils.ValidateBackupCode(code)
			if err != nil {
				fmt.Printf("⚠️  [TOTP_ENABLE] Failed to normalize backup code: %v\n", err)
				continue
			}
			
			// Hash the NORMALIZED backup code (bcrypt)
			codeHash, err := utils.HashPassword(normalizedCode)
			if err != nil {
				fmt.Printf("⚠️  [TOTP_ENABLE] Failed to hash backup code: %v\n", err)
				continue
			}

			// Save to database
			backupCode := models.BackupCode{
				UserID:   userID,
				CodeHash: codeHash,
				IsUsed:   false,
			}

			if err := h.db.Create(&backupCode).Error; err != nil {
				fmt.Printf("⚠️  [TOTP_ENABLE] Failed to save backup code: %v\n", err)
			}
		}
		fmt.Printf("✅ [TOTP_ENABLE] Backup codes saved successfully\n")
	} else {
		fmt.Printf("⚠️  [TOTP_ENABLE] No backup codes to save!\n")
	}

	// Clear temporary cache
	if h.cache != nil {
		h.cache.Delete(cacheKey)
	}

	// If cache was empty, return the NEW backup codes to user
	if cacheEmpty && len(backupCodes) > 0 {
		return c.JSON(fiber.Map{
			"message":      "TOTP 2FA enabled successfully",
			"backup_codes": backupCodes,
			"warning":      "Backend was restarted. Please save these NEW backup codes!",
		})
	}

	return c.JSON(fiber.Map{
		"message": "TOTP 2FA enabled successfully",
	})
}

// DisableTOTP disables TOTP 2FA for the user
//
// POST /api/totp/disable
// Body: { "code": "123456" }
//
// This endpoint:
// 1. Verifies the current TOTP code
// 2. If valid, disables TOTP 2FA
// 3. Clears the encrypted secret from database
//
// Response:
//
//	{
//	  "message": "TOTP 2FA disabled successfully"
//	}
func (h *TOTPHandler) DisableTOTP(c *fiber.Ctx) error {
	// Get user from context
	userIDVal := c.Locals("userID")
	if userIDVal == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	userID, ok := userIDVal.(uuid.UUID)
	if !ok {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid user ID format",
		})
	}

	// Parse request body
	var req struct {
		Code string `json:"code"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	if req.Code == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "TOTP code is required to disable 2FA",
		})
	}

	// Verify the TOTP code before disabling
	valid, err := h.totpService.VerifyTOTPCode(userID, req.Code)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": err.Error(),
		})
	}

	if !valid {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid TOTP code. Cannot disable 2FA.",
		})
	}

	// Disable TOTP
	if err := h.totpService.DisableTOTP(userID); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": fmt.Sprintf("Failed to disable TOTP: %v", err),
		})
	}

	return c.JSON(fiber.Map{
		"message": "TOTP 2FA disabled successfully",
	})
}

// VerifyTOTP verifies a TOTP code (used during login or sensitive operations)
//
// POST /api/totp/verify
// Body: { "code": "123456" }
//
// This endpoint verifies a TOTP code for an authenticated user.
// It's used during:
// - Login process (after password verification)
// - Sensitive operations (change email, phone, etc.)
//
// Response:
//
//	{
//	  "valid": true
//	}
func (h *TOTPHandler) VerifyTOTP(c *fiber.Ctx) error {
	// Get user from context
	userIDVal := c.Locals("userID")
	if userIDVal == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	userID, ok := userIDVal.(uuid.UUID)
	if !ok {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid user ID format",
		})
	}

	// Parse request body
	var req struct {
		Code string `json:"code"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	if req.Code == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "TOTP code is required",
		})
	}

	// Verify the TOTP code
	valid, err := h.totpService.VerifyTOTPCode(userID, req.Code)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": err.Error(),
		})
	}

	return c.JSON(fiber.Map{
		"valid": valid,
	})
}

// GetTOTPStatus returns the current TOTP 2FA status for the user
//
// GET /api/totp/status
//
// Response:
//
//	{
//	  "enabled": true,
//	  "has_backup_codes": true,
//	  "backup_codes_remaining": 8
//	}
//
// 🔥 FIX: Allow unauthenticated users (return null/empty response)
func (h *TOTPHandler) GetTOTPStatus(c *fiber.Ctx) error {
	// Get user from context (optional - may be nil if not logged in)
	userIDVal := c.Locals("userID")
	if userIDVal == nil {
		// 🔥 FIX: Return empty status for unauthenticated users (no error!)
		return c.JSON(fiber.Map{
			"enabled":                false,
			"has_backup_codes":       false,
			"backup_codes_remaining": 0,
		})
	}

	userID, ok := userIDVal.(uuid.UUID)
	if !ok {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid user ID format",
		})
	}

	// Get user from database
	var user models.User
	if err := h.db.First(&user, "id = ?", userID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "User not found",
		})
	}

	// ✅ FIX: Query backup codes from database
	var unusedCodeCount int64
	h.db.Model(&models.BackupCode{}).
		Where("user_id = ? AND is_used = ?", userID, false).
		Count(&unusedCodeCount)
	
	fmt.Printf("📊 [TOTP_STATUS] User %s has %d unused backup codes\n", userID, unusedCodeCount)

	return c.JSON(fiber.Map{
		"enabled":                user.TOTPEnabled,
		"has_backup_codes":       unusedCodeCount > 0,
		"backup_codes_remaining": unusedCodeCount,
	})
}

// ClearTempTOTPSecret clears temporary TOTP setup data
//
// POST /api/totp/clear-temp
//
// This endpoint clears temporary TOTP secret from cache and database
// when user closes the setup modal without completing setup.
// This prevents confusion from multiple QR code generations.
//
// Response:
//
//	{
//	  "message": "Temporary TOTP data cleared"
//	}
func (h *TOTPHandler) ClearTempTOTPSecret(c *fiber.Ctx) error {
	// Get user from context
	userIDVal := c.Locals("userID")
	if userIDVal == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	userID, ok := userIDVal.(uuid.UUID)
	if !ok {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid user ID format",
		})
	}

	fmt.Printf("🧹 [TOTP_CLEAR] Clearing temp TOTP data for user: %s\n", userID)

	// Clear cache
	cacheKey := fmt.Sprintf("totp_setup:%s", userID.String())
	if h.cache != nil {
		h.cache.Delete(cacheKey)
		fmt.Printf("✅ [TOTP_CLEAR] Cleared cache: %s\n", cacheKey)
	}

	// Clear database fallback (only if TOTP is not enabled)
	var user models.User
	if err := h.db.First(&user, "id = ?", userID).Error; err == nil {
		if !user.TOTPEnabled {
			// Clear temp secret only if TOTP is not enabled
			h.db.Model(&user).Updates(map[string]interface{}{
				"totp_secret": "",
			})
			fmt.Printf("✅ [TOTP_CLEAR] Cleared database temp secret\n")
		}
	}

	return c.JSON(fiber.Map{
		"message": "Temporary TOTP data cleared",
	})
}

// RegenerateBackupCodes generates new backup codes
//
// POST /api/totp/backup-codes/regenerate
// Body: { "code": "123456" }
//
// This endpoint:
// 1. Verifies the current TOTP code
// 2. Generates new backup codes
// 3. Invalidates old backup codes
// 4. Returns new backup codes
//
// Response:
//
//	{
//	  "backup_codes": ["ABCD-1234-56", "EFGH-5678-90", ...]
//	}
func (h *TOTPHandler) RegenerateBackupCodes(c *fiber.Ctx) error {
	// Get user from context
	userIDVal := c.Locals("userID")
	if userIDVal == nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	userID, ok := userIDVal.(uuid.UUID)
	if !ok {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid user ID format",
		})
	}

	// Parse request body
	var req struct {
		Code string `json:"code"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	if req.Code == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "TOTP code is required",
		})
	}

	// Verify the TOTP code
	valid, err := h.totpService.VerifyTOTPCode(userID, req.Code)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": err.Error(),
		})
	}

	if !valid {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid TOTP code",
		})
	}

	// Generate new backup codes
	backupCodes, err := utils.GenerateBackupCodes(8)
	if err != nil {
		fmt.Printf("❌ [REGEN_BACKUP] Failed to generate codes: %v\n", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to generate backup codes",
		})
	}
	fmt.Printf("✅ [REGEN_BACKUP] Generated %d new backup codes\n", len(backupCodes))

	// ✅ FIX 1: Invalidate ALL old backup codes
	fmt.Printf("🗑️  [REGEN_BACKUP] Deleting old backup codes for user %s\n", userID)
	if err := h.db.Where("user_id = ?", userID).Delete(&models.BackupCode{}).Error; err != nil {
		fmt.Printf("❌ [REGEN_BACKUP] Failed to delete old codes: %v\n", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to delete old backup codes",
		})
	}
	fmt.Printf("✅ [REGEN_BACKUP] Old backup codes deleted\n")

	// ✅ FIX 2: Save new codes to database
	fmt.Printf("💾 [REGEN_BACKUP] Saving %d new backup codes to database\n", len(backupCodes))
	savedCount := 0
	for _, code := range backupCodes {
		// Normalize BEFORE hashing (same as VerifyAndEnableTOTP logic)
		normalizedCode, err := utils.ValidateBackupCode(code)
		if err != nil {
			fmt.Printf("⚠️  [REGEN_BACKUP] Failed to normalize backup code: %v\n", err)
			continue
		}

		// Hash the normalized code (bcrypt)
		codeHash, err := utils.HashPassword(normalizedCode)
		if err != nil {
			fmt.Printf("⚠️  [REGEN_BACKUP] Failed to hash backup code: %v\n", err)
			continue
		}

		// Save to database
		backupCode := models.BackupCode{
			UserID:   userID,
			CodeHash: codeHash,
			IsUsed:   false,
		}

		if err := h.db.Create(&backupCode).Error; err != nil {
			fmt.Printf("⚠️  [REGEN_BACKUP] Failed to save backup code: %v\n", err)
			continue
		}
		savedCount++
	}
	
	if savedCount == 0 {
		fmt.Printf("❌ [REGEN_BACKUP] No backup codes were saved!\n")
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to save backup codes to database",
		})
	}
	
	fmt.Printf("✅ [REGEN_BACKUP] Successfully saved %d backup codes\n", savedCount)

	return c.JSON(fiber.Map{
		"backup_codes": backupCodes,
		"message":      "Backup codes regenerated successfully. Please save them securely!",
	})
}
