package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"time"

	"custom-backend/configs"
	"custom-backend/internal/auth"
	"custom-backend/internal/cache"
	"custom-backend/internal/database"
	"custom-backend/internal/jwtutil"
	"custom-backend/internal/models"
	"custom-backend/internal/services"
	"custom-backend/pkg/email"
	"custom-backend/pkg/monitoring"
	"custom-backend/pkg/utils"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type AuthHandler struct {
	db               *database.Database
	cache            *cache.Cache
	config           *configs.Config
	emailClient      email.EmailClient
	telegramNotifier *monitoring.TelegramNotifier
	rs256Signer      *auth.RS256Signer // СТАРОЕ - оставляем для совместимости
	jwtConfig        *jwtutil.Config   // НОВОЕ - основной способ
}

func NewAuthHandler(db *database.Database, cache *cache.Cache, config *configs.Config, emailClient email.EmailClient, telegramNotifier *monitoring.TelegramNotifier) *AuthHandler {
	handler := &AuthHandler{
		db:               db,
		cache:            cache,
		config:           config,
		emailClient:      emailClient,
		telegramNotifier: telegramNotifier,
	}

	// НОВАЯ АРХИТЕКТУРА: Инициализируем jwtutil
	jwtCfg, err := jwtutil.LoadFromEnv()
	if err != nil {
		log.Printf("⚠️  [JWTUTIL] Failed to load config: %v", err)
		log.Printf("⚠️  [JWTUTIL] Falling back to old RS256 signer")

		// Fallback на старую систему
		jwtAlg := os.Getenv("JWT_ALG")
		if jwtAlg == "RS256" {
			rs256Config := auth.RS256Config{
				PrivateKeyPEM: os.Getenv("RS256_PRIVATE_PEM"),
				ActiveKID:     os.Getenv("RS256_ACTIVE_KID"),
				Issuer:        os.Getenv("JWT_ISSUER"),
				Audience:      os.Getenv("JWT_AUDIENCE"),
				LeewaySeconds: 60,
			}

			signer, err := auth.NewRS256Signer(rs256Config)
			if err != nil {
				log.Printf("⚠️  [JWT_RS256] Failed to initialize RS256 signer: %v", err)
			} else {
				handler.rs256Signer = signer
				log.Printf("✅ [JWT_RS256] Old RS256 signer initialized (fallback)")
			}
		}
	} else {
		handler.jwtConfig = jwtCfg
		log.Printf("✅ [JWTUTIL] New JWT system initialized (mode: %s, kid: %s)", jwtCfg.Mode, jwtCfg.KID)
	}

	return handler
}

// RegisterRequest represents registration request body
type RegisterRequest struct {
	Username string `json:"username" validate:"required,min=3,max=50"`
	Email    string `json:"email" validate:"required,email"`
	Password string `json:"password" validate:"required,min=8"`
}

// LoginRequest represents login request body
type LoginRequest struct {
	EmailOrUsername string `json:"email" validate:"required"` // Can be email or username
	Password        string `json:"password" validate:"required"`
}

// AuthResponse represents authentication response
type AuthResponse struct {
	User         models.MeUser `json:"user"`
	AccessToken  string        `json:"access_token"`
	RefreshToken string        `json:"refresh_token,omitempty"` // Deprecated: только для обратной совместимости
	TokenType    string        `json:"token_type"`
	ExpiresIn    int64         `json:"expires_in"`
	SessionID    uuid.UUID     `json:"session_id,omitempty"`
}

// Register handles user registration
// POST /api/auth/register
func (h *AuthHandler) Register(c *fiber.Ctx) error {
	var req RegisterRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Validate email format
	if !utils.ValidateEmail(req.Email) {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid email format",
		})
	}

	// Validate username
	if valid, msg := utils.ValidateUsername(req.Username); !valid {
		return c.Status(400).JSON(fiber.Map{
			"error": msg,
		})
	}

	// Validate password strength
	if valid, msg := utils.ValidatePassword(req.Password); !valid {
		return c.Status(400).JSON(fiber.Map{
			"error": msg,
		})
	}

	// Check if username exists
	var existingUser models.User
	if err := h.db.DB.Where("username = ?", req.Username).First(&existingUser).Error; err == nil {
		return c.Status(409).JSON(fiber.Map{
			"error": "Username already taken",
		})
	}

	// Check if email exists
	if err := h.db.DB.Where("email = ?", req.Email).First(&existingUser).Error; err == nil {
		return c.Status(409).JSON(fiber.Map{
			"error": "Email already registered",
		})
	}

	// Hash password
	hashedPassword, err := utils.HashPassword(req.Password)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to process password",
		})
	}

	// Create user with default images
	user := models.User{
		Username:    req.Username,
		Email:       req.Email,
		Password:    hashedPassword,
		DisplayName: req.Username, // Default display name
		AvatarURL:   "https://d1xltpuqw8istm.cloudfront.net/defaults/default-avatar.png",
		HeaderURL:   "https://d1xltpuqw8istm.cloudfront.net/defaults/default-banner.jpg",
	}

	if err := h.db.DB.Create(&user).Error; err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to create user",
		})
	}

	// Generate unique referral code for the new user
	referralCode := models.ReferralCode{
		ID:        uuid.New(),
		UserID:    user.ID,
		Code:      utils.GenerateReferralCode(),
		TotalUses: 0,
		IsActive:  true,
	}

	if err := h.db.DB.Create(&referralCode).Error; err != nil {
		log.Printf("Failed to create referral code: %v", err)
		// Don't fail registration if referral code creation fails
	}

	// Generate email verification code
	securityService := services.NewSecurityService(h.db.DB, h.cache)
	verificationCode, err := securityService.GenerateVerificationCode(
		user.ID,
		models.VerificationTypeEmail,
		models.VerificationMethodEmail,
	)
	if err != nil {
		log.Printf("Failed to generate verification code: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to generate verification code",
		})
	}

	// Send verification email
	log.Printf("📧 [EMAIL] Attempting to send verification email to: %s", user.Email)
	log.Printf("📧 [EMAIL] Verification code: %s (expires in 15min)", verificationCode.Code)
	log.Printf("📧 [EMAIL] User ID: %s", user.ID)

	if h.emailClient != nil {
		if err := h.emailClient.SendVerificationEmail(user.Email, verificationCode.Code); err != nil {
			log.Printf("❌ [EMAIL] Failed to send verification email to %s: %v", user.Email, err)
			return c.Status(500).JSON(fiber.Map{
				"error": "Failed to send verification email",
			})
		}
		log.Printf("✅ [EMAIL] Verification email sent successfully to: %s", user.Email)
	} else {
		log.Printf("❌ [EMAIL] Email service not configured - cannot send verification")
		return c.Status(500).JSON(fiber.Map{
			"error": "Email service not configured",
		})
	}

	// Telegram notification - новая регистрация
	if h.telegramNotifier != nil {
		go h.telegramNotifier.NotifyUserRegistered(user.Username, user.Email)
		log.Printf("📱 [TELEGRAM] Sent registration notification for user: %s", user.Username)
	}

	// НЕ генерируем токены - возвращаем требование email verification
	return c.Status(201).JSON(fiber.Map{
		"user":                        user.ToMe(),
		"requires_email_verification": true,
		"message":                     "Please check your email for verification code",
	})
}

// Login handles user login with security features
// POST /api/auth/login
func (h *AuthHandler) Login(c *fiber.Ctx) error {
	var req LoginRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Get client IP and user agent
	ipAddress := services.GetClientIP(c)
	userAgent := c.Get("User-Agent")

	// Initialize security service
	securityService := services.NewSecurityService(h.db.DB, h.cache)

	// Check for lockouts first
	isLocked, lockoutType, blockedUntil := securityService.CheckLockouts(req.EmailOrUsername, ipAddress)
	if isLocked {
		var message string
		if lockoutType == "ip_blocked" {
			message = fmt.Sprintf("IP address is blocked until %s", blockedUntil.Format("15:04:05"))
		} else {
			message = fmt.Sprintf("Account is locked until %s", blockedUntil.Format("15:04:05"))
		}

		// Record failed attempt
		securityService.RecordLoginAttempt(req.EmailOrUsername, ipAddress, userAgent, false, lockoutType)

		return c.Status(403).JSON(fiber.Map{
			"error":        message,
			"locked_until": blockedUntil,
		})
	}

	// Find user by email OR username (UX improvement)
	var user models.User
	query := h.db.DB.Where("email = ?", req.EmailOrUsername)
	// If input doesn't look like email, also try username
	if !utils.ValidateEmail(req.EmailOrUsername) {
		query = h.db.DB.Where("email = ? OR username = ?", req.EmailOrUsername, req.EmailOrUsername)
	}

	if err := query.First(&user).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			// SECURITY: Perform dummy password check to prevent timing attacks
			// This makes the response time consistent whether user exists or not
			_ = utils.CheckPassword(req.Password, "$2a$10$dummyhashfortimingequalityxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx")

			// Record failed attempt for unknown user
			securityService.RecordLoginAttempt(req.EmailOrUsername, ipAddress, userAgent, false, "user_not_found")

			// UNIFIED ERROR MESSAGE - don't reveal if email/username exists
			return c.Status(401).JSON(fiber.Map{
				"error": "Invalid credentials",
			})
		}
		return c.Status(500).JSON(fiber.Map{
			"error": "Database error",
		})
	}

	// Check if account is soft deleted
	if user.IsDeleted {
		return c.Status(403).JSON(fiber.Map{
			"error":                 "Account has been deleted",
			"deletion_requested_at": user.DeletionRequestedAt,
		})
	}

	// Verify password
	if !utils.CheckPassword(req.Password, user.Password) {
		// Record failed attempt
		securityService.RecordLoginAttempt(user.Email, ipAddress, userAgent, false, "wrong_password")

		// UNIFIED ERROR MESSAGE - same as user_not_found
		return c.Status(401).JSON(fiber.Map{
			"error": "Invalid credentials",
		})
	}

	// ✅ AUTO-RESTORE: Check if account is deactivated and auto-restore if within 30 days
	if user.DeactivatedAt != nil {
		if user.DeletionScheduledAt != nil && time.Now().Before(*user.DeletionScheduledAt) {
			// Within recovery period - AUTO RESTORE
			log.Printf("[AUTO_RESTORE] Restoring deactivated account on login: %s (user_id: %s)", user.Email, user.ID)
			
			// Clear deactivation + device notice token
			if err := h.db.DB.Model(&user).Updates(map[string]interface{}{
				"deactivated_at":            nil,
				"deletion_scheduled_at":     nil,
				"device_notice_token_hash":  "",
				"device_notice_expires_at":  nil,
				"device_notice_created_at":  nil,
			}).Error; err != nil {
				log.Printf("❌ [AUTO_RESTORE] Failed to restore account %s: %v", user.Email, err)
				// Don't fail login - just log error
			} else {
				// Reload user to get updated state
				h.db.DB.First(&user, "id = ?", user.ID)
				log.Printf("✅ [AUTO_RESTORE] Account restored successfully: %s", user.Email)
			}
		} else {
			// Past recovery deadline - account expired
			log.Printf("⚠️  [AUTO_RESTORE] Login attempt for expired deactivated account: %s", user.Email)
			return c.Status(403).JSON(fiber.Map{
				"error": "Account recovery period has expired. Your account has been permanently deleted. Please contact support if you believe this is an error.",
				"code":  "ACCOUNT_EXPIRED",
			})
		}
	}

	// PRIORITY: Check if TOTP is enabled first (stronger than email 2FA)
	if user.TOTPEnabled {
		log.Printf("🔐 [TOTP_LOGIN] User %s requires TOTP verification", user.Email)
		return c.Status(200).JSON(fiber.Map{
			"requires_totp": true,
			"email":         user.Email, // Frontend needs email for step 2
		})
	}

	// OLD EMAIL-BASED 2FA - DISABLED to fix login block issue
	// This was causing users with 2FA/TOTP enabled to get stuck at login
	// Frontend doesn't have email 2FA form after TOTP rollback
	// TODO: Re-enable later with proper frontend implementation
	/*
	if user.Is2FAEnabled {
		log.Printf("🔐 [2FA] User %s requires 2FA (method: %s)", user.Email, user.VerificationMethod)

		// Generate and send 2FA code
		code, err := securityService.GenerateVerificationCode(
			user.ID,
			models.VerificationType2FA,
			models.VerificationMethod(user.VerificationMethod),
		)
		if err != nil {
			log.Printf("❌ [2FA] Failed to generate code for %s: %v", user.Email, err)
			return c.Status(500).JSON(fiber.Map{
				"error": "Failed to generate 2FA code",
			})
		}
		log.Printf("📧 [2FA] Generated code %s for user %s (expires in 5min)", code.Code, user.Email)

		// Send 2FA code via email if method is email
		if user.VerificationMethod == "email" && h.emailClient != nil {
			log.Printf("📧 [2FA] Sending 2FA email to: %s", user.Email)
			if err := h.emailClient.Send2FAEmail(user.Email, code.Code); err != nil {
				log.Printf("❌ [2FA] Failed to send email to %s: %v", user.Email, err)
			} else {
				log.Printf("✅ [2FA] Email sent successfully to: %s", user.Email)
			}
		}

		return c.Status(200).JSON(fiber.Map{
			"requires_2fa":        true,
			"verification_method": user.VerificationMethod,
		})
	}
	*/

	// Генерируем токены через новую систему jwtutil
	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	log.Printf("🔐 [LOGIN-TOKEN-GEN] Starting token generation for user: %s", user.Email)

	var jwtTokens *jwtutil.TokenPair
	var oldTokens *auth.TokenPairWithJTI
	var err error

	if h.jwtConfig != nil {
		// НОВАЯ СИСТЕМА
		log.Printf("✅ [LOGIN-TOKEN-GEN] Using NEW jwtutil system (mode: %s)", h.jwtConfig.Mode)
		jwtTokens, err = jwtutil.GenerateTokenPair(h.jwtConfig, user.ID.String(), user.Email, user.Role, 1)

		if err == nil {
			log.Printf("✅✅✅ [LOGIN-TOKEN-GEN] Tokens generated successfully!")
			log.Printf("✅ [LOGIN-TOKEN-GEN] Access UUID: %s", jwtTokens.AccessUUID)
			log.Printf("✅ [LOGIN-TOKEN-GEN] Refresh UUID: %s", jwtTokens.RefreshUUID)

			// Сохраняем UUIDs в Redis для revocation check
			ctx := context.Background()
			accessTTL := jwtTokens.AccessExpires.Sub(time.Now())
			refreshTTL := jwtTokens.RefreshExpires.Sub(time.Now())

			if err := h.cache.Client.Set(ctx, jwtTokens.AccessUUID, user.ID.String(), accessTTL).Err(); err != nil {
				log.Printf("⚠️  [LOGIN-TOKEN-GEN] Failed to save access UUID to Redis: %v", err)
			}
			if err := h.cache.Client.Set(ctx, jwtTokens.RefreshUUID, user.ID.String(), refreshTTL).Err(); err != nil {
				log.Printf("⚠️  [LOGIN-TOKEN-GEN] Failed to save refresh UUID to Redis: %v", err)
			}
			log.Printf("✅ [LOGIN-TOKEN-GEN] Token UUIDs saved to Redis")
		}
	} else if h.rs256Signer != nil {
		// СТАРАЯ СИСТЕМА (fallback)
		log.Printf("⚠️  [LOGIN-TOKEN-GEN] Using OLD RS256 system (fallback)")
		oldTokens, err = h.rs256Signer.GenerateTokenPairRS256(
			user.ID,
			user.Username,
			user.Email,
			user.Role,
			1,
			h.config.JWT.AccessExpiry,
			h.config.JWT.RefreshExpiry,
		)
	} else {
		// HS256 fallback (совсем старая система)
		log.Printf("⚠️  [LOGIN-TOKEN-GEN] Using HS256 fallback")
		oldTokens, err = auth.GenerateTokenPair(
			user.ID,
			user.Username,
			user.Email,
			user.Role,
			h.config.JWT.AccessSecret,
			h.config.JWT.RefreshSecret,
			h.config.JWT.AccessExpiry,
			h.config.JWT.RefreshExpiry,
			h.config.JWT.Issuer,
			h.config.JWT.Audience,
		)
	}

	if err != nil {
		log.Printf("❌ [LOGIN-TOKEN-GEN] Token generation failed: %v", err)
		log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to generate tokens",
		})
	}

	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	// Определяем какие токены использовать
	var accessToken, refreshToken string
	var refreshJTI uuid.UUID
	var expiresIn int64
	var expiresAt time.Time

	if jwtTokens != nil {
		accessToken = jwtTokens.AccessToken
		refreshToken = jwtTokens.RefreshToken
		// Конвертируем string JTI из новой системы в uuid.UUID
		refreshJTI, err = uuid.Parse(jwtTokens.RefreshJTI)
		if err != nil {
			log.Printf("❌ [LOGIN-TOKEN-GEN] Failed to parse refresh JTI: %v", err)
			return c.Status(500).JSON(fiber.Map{
				"error": "Failed to process token",
			})
		}
		expiresIn = jwtTokens.ExpiresIn
		expiresAt = jwtTokens.RefreshExpires
	} else {
		accessToken = oldTokens.AccessToken
		refreshToken = oldTokens.RefreshToken
		refreshJTI = oldTokens.RefreshJTI // Уже uuid.UUID
		expiresIn = oldTokens.ExpiresIn
		expiresAt = time.Now().Add(time.Duration(h.config.JWT.RefreshExpiry) * 24 * time.Hour)
	}

	// Create enhanced session
	sessionService := services.NewSessionService(h.db.DB, h.cache)
	refreshTokenHash, _ := utils.HashPassword(refreshToken)

	session, err := sessionService.CreateSession(user.ID, c, refreshTokenHash, refreshJTI, expiresAt)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to create session",
		})
	}

	// Record successful login
	securityService.RecordLoginAttempt(user.Email, ipAddress, userAgent, true, "")

	// Update last active
	now := time.Now()
	user.LastActiveAt = &now
	h.db.DB.Save(&user)

	// CRITICAL FIX: Cookie configuration for development (cross-origin)
	// In development: frontend (localhost:5173) calls backend (localhost:8080) = cross-origin
	// SameSite=Lax prevents cookies from being sent in cross-origin POST requests
	// Solution: In dev, don't set SameSite (empty string = no SameSite header)
	var cookieSameSite string
	var cookieSecure bool
	
	if h.config.Server.Env == "production" || 
		h.config.Server.Env == "staging" || 
		h.config.Server.Env == "prod" {
		// Production: use SameSite=None with Secure=true (HTTPS required)
		cookieSameSite = "None"
		cookieSecure = true
	} else {
		// Development: no SameSite for cross-origin compatibility (HTTP)
		cookieSameSite = "" // Empty = browser default, allows cross-origin
		cookieSecure = false
	}

	log.Printf("🍪 [LOGIN-COOKIE] Setting refresh_token cookie (SameSite=%s, Secure=%v)", 
		cookieSameSite, cookieSecure)

	// НЕ кладём access_token в cookie - RS256 токены слишком большие (431 error)!
	// access_token возвращается в JSON, клиент сохранит в sessionStorage
	// Устанавливаем только refresh_token в cookie
	c.Cookie(&fiber.Cookie{
		Name:     "refresh_token",
		Value:    refreshToken,
		HTTPOnly: true,
		Secure:   cookieSecure,
		SameSite: cookieSameSite,
		MaxAge:   86400 * h.config.JWT.RefreshExpiry,
		Path:     "/",
	})

	log.Printf("✅ [LOGIN-COOKIE] Cookie set successfully for user: %s", user.Email)

	// Создаем ответ
	response := fiber.Map{
		"user":         user.ToMe(),
		"access_token": accessToken,
		"token_type":   "Bearer",
		"expires_in":   expiresIn,
		"session_id":   session.ID,
	}

	// Включаем refresh_token только если клиент явно запросил
	if c.Get("X-Include-Refresh-Token") == "true" {
		response["refresh_token"] = refreshToken
	}

	return c.JSON(response)
}

// Logout handles user logout
// POST /api/auth/logout
func (h *AuthHandler) Logout(c *fiber.Ctx) error {
	// Try to revoke refresh token if present in cookie
	if refreshCookie := c.Cookies("refresh_token"); refreshCookie != "" {
		// Validate and extract JTI to revoke session
		if claims, err := auth.ValidateRefreshToken(refreshCookie, h.config.JWT.RefreshSecret); err == nil {
			// Revoke this specific session
			h.db.DB.Where("jti = ?", claims.JTI).Delete(&models.Session{})
			log.Printf("🚪 [LOGOUT] Revoked session with JTI: %s", claims.JTI)
		}
	}

	// Clear refresh_token cookie (multiple variants for domain/path compatibility)
	// Variant 1: No domain (default)
	c.Cookie(&fiber.Cookie{
		Name:     "refresh_token",
		Value:    "",
		HTTPOnly: true,
		Secure:   h.config.Server.Env == "production",
		SameSite: "Lax",
		MaxAge:   -1,
		Path:     "/",
	})

	// Variant 2: Explicit domain (for subdomain scenarios)
	if h.config.Server.Env == "production" {
		c.Cookie(&fiber.Cookie{
			Name:     "refresh_token",
			Value:    "",
			Domain:   ".tyriantrade.com", // Clear for all subdomains
			HTTPOnly: true,
			Secure:   true,
			SameSite: "Lax",
			MaxAge:   -1,
			Path:     "/",
		})
	}

	log.Printf("🚪 [LOGOUT] Cookies cleared successfully")

	return c.JSON(fiber.Map{
		"message": "Logged out successfully",
	})
}

// ClearAllCookies clears all authentication cookies (for migration cleanup)
// POST /api/auth/clear-cookies
func (h *AuthHandler) ClearAllCookies(c *fiber.Ctx) error {
	log.Printf("🧹 [CLEAR_COOKIES] Clearing all cookies for client")

	// List of all known cookie names that might exist
	cookieNames := []string{
		"access_token",  // Old RS256 access token (big, causes 431)
		"refresh_token", // Current refresh token
		"session_id",    // Legacy session ID
		"device_id",     // Legacy device tracking
	}

	// Determine SameSite based on environment
	var cookieSameSite string
	if h.config.Server.Env == "production" ||
		h.config.Server.Env == "staging" ||
		h.config.Server.Env == "prod" {
		cookieSameSite = "None"
	} else {
		cookieSameSite = "Lax"
	}

	// Clear each cookie with multiple variants for compatibility
	for _, name := range cookieNames {
		// Variant 1: No domain (default)
		c.Cookie(&fiber.Cookie{
			Name:     name,
			Value:    "",
			HTTPOnly: true,
			Secure:   h.config.Server.Env == "production",
			SameSite: cookieSameSite,
			MaxAge:   -1,
			Path:     "/",
		})

		// Variant 2: With explicit domain (for production subdomain scenarios)
		if h.config.Server.Env == "production" {
			c.Cookie(&fiber.Cookie{
				Name:     name,
				Value:    "",
				Domain:   ".tyriantrade.com", // Clear for all subdomains
				HTTPOnly: true,
				Secure:   true,
				SameSite: cookieSameSite,
				MaxAge:   -1,
				Path:     "/",
			})
		}

		log.Printf("🧹 [CLEAR_COOKIES] Cleared cookie: %s", name)
	}

	log.Printf("✅ [CLEAR_COOKIES] All cookies cleared successfully")

	return c.JSON(fiber.Map{
		"success": true,
		"message": "All cookies cleared",
		"cleared": cookieNames,
	})
}

// Login2FA handles 2FA verification
// POST /api/auth/login/2fa
func (h *AuthHandler) Login2FA(c *fiber.Ctx) error {
	type TwoFactorRequest struct {
		Email string `json:"email" validate:"required,email"`
		Code  string `json:"code" validate:"required,len=6"`
	}

	var req TwoFactorRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Find user
	var user models.User
	if err := h.db.DB.Where("email = ?", req.Email).First(&user).Error; err != nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "User not found",
		})
	}

	// Verify 2FA code
	securityService := services.NewSecurityService(h.db.DB, h.cache)
	valid, err := securityService.VerifyCode(user.ID, req.Code, models.VerificationType2FA)
	if err != nil || !valid {
		// Record failed 2FA attempt
		ipAddress := services.GetClientIP(c)
		userAgent := c.Get("User-Agent")
		securityService.RecordLoginAttempt(req.Email, ipAddress, userAgent, false, "invalid_2fa_code")

		return c.Status(401).JSON(fiber.Map{
			"error": "Invalid or expired 2FA code",
		})
	}

	// Generate tokens (dual-mode: RS256 if available, HS256 fallback)
	var tokens *auth.TokenPairWithJTI

	if h.rs256Signer != nil {
		// RS256 mode
		log.Printf("🔐 [2FA] Generating RS256 tokens for user: %s", user.Email)
		tokens, err = h.rs256Signer.GenerateTokenPairRS256(
			user.ID,
			user.Username,
			user.Email,
			user.Role,
			1, // tokenVersion (default)
			h.config.JWT.AccessExpiry,
			h.config.JWT.RefreshExpiry,
		)
	} else {
		// HS256 fallback
		log.Printf("🔐 [2FA] Generating HS256 tokens for user: %s", user.Email)
		tokens, err = auth.GenerateTokenPair(
			user.ID,
			user.Username,
			user.Email,
			user.Role,
			h.config.JWT.AccessSecret,
			h.config.JWT.RefreshSecret,
			h.config.JWT.AccessExpiry,
			h.config.JWT.RefreshExpiry,
			h.config.JWT.Issuer,   // NEW: добавляем issuer
			h.config.JWT.Audience, // NEW: добавляем audience
		)
	}

	if err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to generate tokens",
		})
	}

	// Create session
	sessionService := services.NewSessionService(h.db.DB, h.cache)
	refreshTokenHash, _ := utils.HashPassword(tokens.RefreshToken)
	expiresAt := time.Now().Add(time.Duration(h.config.JWT.RefreshExpiry) * 24 * time.Hour)

	session, err := sessionService.CreateSession(user.ID, c, refreshTokenHash, tokens.RefreshJTI, expiresAt)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to create session",
		})
	}

	// Record successful login with 2FA
	ipAddress := services.GetClientIP(c)
	userAgent := c.Get("User-Agent")
	securityService.RecordLoginAttempt(req.Email, ipAddress, userAgent, true, "2fa_success")

	// Update last active
	now := time.Now()
	user.LastActiveAt = &now
	h.db.DB.Save(&user)

	// Determine SameSite based on environment (same logic as OAuth)
	var cookieSameSite string
	if h.config.Server.Env == "production" ||
		h.config.Server.Env == "staging" ||
		h.config.Server.Env == "prod" {
		cookieSameSite = "None"
	} else {
		cookieSameSite = "Lax"
	}

	// НЕ кладём access_token в cookie - RS256 токены слишком большие (431 error)!
	// access_token возвращается в JSON, клиент сохранит в sessionStorage
	// Устанавливаем только refresh_token в cookie
	c.Cookie(&fiber.Cookie{
		Name:     "refresh_token",
		Value:    tokens.RefreshToken,
		HTTPOnly: true,
		Secure:   h.config.Server.Env == "production",
		SameSite: cookieSameSite,
		MaxAge:   86400 * h.config.JWT.RefreshExpiry,
		Path:     "/",
	})

	// Проверяем заголовок для обратной совместимости
	includeRefreshToken := c.Get("X-Include-Refresh-Token") == "true"

	// Создаем ответ БЕЗ refresh_token
	response := fiber.Map{
		"user":         user.ToMe(),
		"access_token": tokens.AccessToken,
		"token_type":   "Bearer",
		"expires_in":   tokens.ExpiresIn,
		"session_id":   session.ID,
	}

	// Включаем refresh_token только если клиент явно запросил (для обратной совместимости)
	if includeRefreshToken {
		response["refresh_token"] = tokens.RefreshToken
	}

	return c.JSON(response)
}


// LoginTOTP handles TOTP verification for login
// POST /api/auth/login/totp
func (h *AuthHandler) LoginTOTP(c *fiber.Ctx) error {
	type TOTPLoginRequest struct {
		Email string `json:"email" validate:"required,email"`
		Code  string `json:"code" validate:"required,len=6"`
	}

	var req TOTPLoginRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	log.Printf("🔐 [TOTP_LOGIN] TOTP verification attempt for: %s", req.Email)

	// Find user
	var user models.User
	if err := h.db.DB.Where("email = ?", req.Email).First(&user).Error; err != nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "User not found",
		})
	}

	// Verify user has TOTP enabled
	if !user.TOTPEnabled {
		log.Printf("⚠️  [TOTP_LOGIN] User %s does not have TOTP enabled", req.Email)
		return c.Status(400).JSON(fiber.Map{
			"error": "TOTP is not enabled for this user",
		})
	}

	// Detect code type by length: 6 digits = TOTP, 10 chars = backup code
	codeType := "totp"
	if len(req.Code) >= 10 {
		codeType = "backup"
		log.Printf("🔑 [TOTP_LOGIN] Detected backup code attempt (length: %d)", len(req.Code))
	}

	var valid bool
	var err error

	if codeType == "backup" {
		// Normalize backup code (remove hyphens, uppercase)
		normalizedCode, validateErr := utils.ValidateBackupCode(req.Code)
		if validateErr != nil {
			log.Printf("❌ [TOTP_LOGIN] Invalid backup code format for %s: %v", req.Email, validateErr)
			return c.Status(401).JSON(fiber.Map{
				"error": "Invalid backup code format",
				"code":  "INVALID_BACKUP_CODE",
			})
		}

		log.Printf("🔍 [TOTP_LOGIN] Checking backup codes for user %s", user.ID)

		// Find all unused backup codes for user
		var backupCodes []models.BackupCode
		if err := h.db.DB.Where("user_id = ? AND is_used = ?", user.ID, false).Find(&backupCodes).Error; err != nil {
			log.Printf("❌ [TOTP_LOGIN] Database error fetching backup codes: %v", err)
			return c.Status(500).JSON(fiber.Map{
				"error": "Failed to verify backup code",
			})
		}

		log.Printf("🔍 [TOTP_LOGIN] Found %d unused backup codes", len(backupCodes))

		// Check each backup code hash
		valid = false
		var matchedBackupCode *models.BackupCode
		for i := range backupCodes {
			if utils.CheckPassword(normalizedCode, backupCodes[i].CodeHash) {
				valid = true
				matchedBackupCode = &backupCodes[i]
				log.Printf("✅ [TOTP_LOGIN] Backup code matched! ID: %s", matchedBackupCode.ID)
				break
			}
		}

		if !valid {
			// Record failed attempt
			ipAddress := services.GetClientIP(c)
			userAgent := c.Get("User-Agent")
			securityService := services.NewSecurityService(h.db.DB, h.cache)
			securityService.RecordLoginAttempt(req.Email, ipAddress, userAgent, false, "invalid_backup_code")

			log.Printf("❌ [TOTP_LOGIN] No matching backup code found for %s", req.Email)
			return c.Status(401).JSON(fiber.Map{
				"error": "Invalid or already used backup code",
				"code":  "INVALID_BACKUP_CODE",
			})
		}

		// Mark backup code as used (one-time use)
		now := time.Now()
		if err := h.db.DB.Model(matchedBackupCode).Updates(map[string]interface{}{
			"is_used": true,
			"used_at": now,
		}).Error; err != nil {
			log.Printf("⚠️  [TOTP_LOGIN] Failed to mark backup code as used: %v", err)
		} else {
			log.Printf("✅ [TOTP_LOGIN] Backup code marked as used")
		}

		log.Printf("✅ [TOTP_LOGIN] Valid backup code for %s", req.Email)

	} else {
		// Regular TOTP code verification
		totpService := services.NewTOTPService(h.db.DB, h.cache)
		valid, err = totpService.VerifyTOTPCode(user.ID, req.Code)
		if err != nil || !valid {
			// Record failed TOTP attempt
			ipAddress := services.GetClientIP(c)
			userAgent := c.Get("User-Agent")
			securityService := services.NewSecurityService(h.db.DB, h.cache)
			securityService.RecordLoginAttempt(req.Email, ipAddress, userAgent, false, "invalid_totp_code")

			log.Printf("❌ [TOTP_LOGIN] Invalid TOTP code for %s: %v", req.Email, err)
			return c.Status(401).JSON(fiber.Map{
				"error": "Invalid TOTP code",
				"code":  "INVALID_TOTP",
			})
		}

		log.Printf("✅ [TOTP_LOGIN] Valid TOTP code for %s", req.Email)
	}

	// Generate tokens (same as normal login)
	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	log.Printf("🔐 [TOTP_LOGIN-TOKEN-GEN] Starting token generation for user: %s", user.Email)

	var jwtTokens *jwtutil.TokenPair
	var oldTokens *auth.TokenPairWithJTI
	var err2 error

	if h.jwtConfig != nil {
		// НОВАЯ СИСТЕМА
		log.Printf("✅ [TOTP_LOGIN-TOKEN-GEN] Using NEW jwtutil system (mode: %s)", h.jwtConfig.Mode)
		jwtTokens, err2 = jwtutil.GenerateTokenPair(h.jwtConfig, user.ID.String(), user.Email, user.Role, 1)

		if err2 == nil {
			log.Printf("✅ [TOTP_LOGIN-TOKEN-GEN] Tokens generated successfully!")

			// Сохраняем UUIDs в Redis для revocation check
			ctx := context.Background()
			accessTTL := jwtTokens.AccessExpires.Sub(time.Now())
			refreshTTL := jwtTokens.RefreshExpires.Sub(time.Now())

			if err := h.cache.Client.Set(ctx, jwtTokens.AccessUUID, user.ID.String(), accessTTL).Err(); err != nil {
				log.Printf("⚠️  [TOTP_LOGIN-TOKEN-GEN] Failed to save access UUID to Redis: %v", err)
			}
			if err := h.cache.Client.Set(ctx, jwtTokens.RefreshUUID, user.ID.String(), refreshTTL).Err(); err != nil {
				log.Printf("⚠️  [TOTP_LOGIN-TOKEN-GEN] Failed to save refresh UUID to Redis: %v", err)
			}
		}
	} else if h.rs256Signer != nil {
		log.Printf("⚠️  [TOTP_LOGIN-TOKEN-GEN] Using OLD RS256 system (fallback)")
		oldTokens, err2 = h.rs256Signer.GenerateTokenPairRS256(
			user.ID,
			user.Username,
			user.Email,
			user.Role,
			1,
			h.config.JWT.AccessExpiry,
			h.config.JWT.RefreshExpiry,
		)
	} else {
		log.Printf("⚠️  [TOTP_LOGIN-TOKEN-GEN] Using HS256 fallback")
		oldTokens, err2 = auth.GenerateTokenPair(
			user.ID,
			user.Username,
			user.Email,
			user.Role,
			h.config.JWT.AccessSecret,
			h.config.JWT.RefreshSecret,
			h.config.JWT.AccessExpiry,
			h.config.JWT.RefreshExpiry,
			h.config.JWT.Issuer,
			h.config.JWT.Audience,
		)
	}

	if err2 != nil {
		log.Printf("❌ [TOTP_LOGIN-TOKEN-GEN] Token generation failed: %v", err2)
		log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to generate tokens",
		})
	}

	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	// Определяем какие токены использовать
	var accessToken, refreshToken string
	var refreshJTI uuid.UUID
	var expiresIn int64
	var expiresAt time.Time

	if jwtTokens != nil {
		accessToken = jwtTokens.AccessToken
		refreshToken = jwtTokens.RefreshToken
		refreshJTI, err2 = uuid.Parse(jwtTokens.RefreshJTI)
		if err2 != nil {
			return c.Status(500).JSON(fiber.Map{
				"error": "Failed to process token",
			})
		}
		expiresIn = jwtTokens.ExpiresIn
		expiresAt = jwtTokens.RefreshExpires
	} else {
		accessToken = oldTokens.AccessToken
		refreshToken = oldTokens.RefreshToken
		refreshJTI = oldTokens.RefreshJTI
		expiresIn = oldTokens.ExpiresIn
		expiresAt = time.Now().Add(time.Duration(h.config.JWT.RefreshExpiry) * 24 * time.Hour)
	}

	// Create session
	sessionService := services.NewSessionService(h.db.DB, h.cache)
	refreshTokenHash, _ := utils.HashPassword(refreshToken)
	session, err := sessionService.CreateSession(user.ID, c, refreshTokenHash, refreshJTI, expiresAt)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to create session",
		})
	}

	// Record successful TOTP login
	ipAddress := services.GetClientIP(c)
	userAgent := c.Get("User-Agent")
	securityService := services.NewSecurityService(h.db.DB, h.cache)
	securityService.RecordLoginAttempt(req.Email, ipAddress, userAgent, true, "totp_success")

	// Update last active
	now := time.Now()
	user.LastActiveAt = &now
	h.db.DB.Save(&user)

	// Cookie configuration
	var cookieSameSite string
	var cookieSecure bool
	
	if h.config.Server.Env == "production" || 
		h.config.Server.Env == "staging" || 
		h.config.Server.Env == "prod" {
		cookieSameSite = "None"
		cookieSecure = true
	} else {
		cookieSameSite = ""
		cookieSecure = false
	}

	// Set refresh_token cookie
	c.Cookie(&fiber.Cookie{
		Name:     "refresh_token",
		Value:    refreshToken,
		HTTPOnly: true,
		Secure:   cookieSecure,
		SameSite: cookieSameSite,
		MaxAge:   86400 * h.config.JWT.RefreshExpiry,
		Path:     "/",
	})

	log.Printf("✅ [TOTP_LOGIN] Login successful for user: %s", user.Email)

	// Return response
	return c.JSON(fiber.Map{
		"user":         user.ToMe(),
		"access_token": accessToken,
		"token_type":   "Bearer",
		"expires_in":   expiresIn,
		"session_id":   session.ID,
	})
}
// RefreshToken handles token refresh with rotation and reuse detection
// POST /api/auth/refresh
func (h *AuthHandler) RefreshToken(c *fiber.Ctx) error {
	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	log.Printf("🔄 [REFRESH-REQUEST] New refresh token request")
	log.Printf("🔄 [REFRESH-REQUEST] Origin: %s", c.Get("Origin"))
	log.Printf("🔄 [REFRESH-REQUEST] Referer: %s", c.Get("Referer"))
	
	// Log ALL cookies received
	allCookies := c.Context().Request.Header.Cookie("refresh_token")
	log.Printf("🍪 [REFRESH-REQUEST] Raw Cookie header for refresh_token: %s", string(allCookies))
	
	// Сначала пробуем получить из cookie
	refreshToken := c.Cookies("refresh_token")
	log.Printf("🍪 [REFRESH-REQUEST] refresh_token from c.Cookies(): %s", 
		func() string {
			if refreshToken == "" {
				return "EMPTY / NOT FOUND"
			}
			return refreshToken[:20] + "..."
		}())

	// Если нет в cookie, пробуем из body (для обратной совместимости / мобильных)
	if refreshToken == "" {
		log.Printf("⚠️  [REFRESH-REQUEST] No refresh_token in cookies, trying request body...")
		type RefreshRequest struct {
			RefreshToken string `json:"refresh_token"`
		}

		var req RefreshRequest
		if err := c.BodyParser(&req); err == nil && req.RefreshToken != "" {
			refreshToken = req.RefreshToken
			log.Printf("✅ [REFRESH-REQUEST] Found refresh_token in body")
		}
	}

	if refreshToken == "" {
		log.Printf("❌ [REFRESH-REQUEST] CRITICAL: No refresh_token provided in cookies OR body!")
		log.Printf("❌ [REFRESH-REQUEST] This means browser is NOT sending the cookie")
		log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		return c.Status(401).JSON(fiber.Map{
			"error": "Invalid refresh token",
		})
	}

	log.Printf("🔄 [REFRESH-VALIDATE] Starting refresh token validation")

	// Валидация refresh token с поддержкой RS256 и HS256
	var userID uuid.UUID
	var jti uuid.UUID
	var validationError error

	// Попытка 1: RS256 валидация (для OAuth токенов)
	if h.jwtConfig != nil {
		log.Printf("🔄 [REFRESH-VALIDATE] Trying RS256 validation with jwtutil")
		customClaims, err := jwtutil.ParseAndValidate(h.jwtConfig, refreshToken)
		if err == nil {
			log.Printf("✅ [REFRESH-VALIDATE] RS256 refresh token validated successfully")
			userID, err = uuid.Parse(customClaims.UserID)
			if err != nil {
				log.Printf("❌ [REFRESH-VALIDATE] Failed to parse UserID from RS256 token: %v", err)
				validationError = err
			} else {
				jti, err = uuid.Parse(customClaims.ID)
				if err != nil {
					log.Printf("❌ [REFRESH-VALIDATE] Failed to parse JTI from RS256 token: %v", err)
					validationError = err
				} else {
					log.Printf("✅ [REFRESH-VALIDATE] RS256 token parsed - UserID: %s, JTI: %s", userID, jti)
					validationError = nil
				}
			}
		} else {
			log.Printf("⚠️  [REFRESH-VALIDATE] RS256 validation failed: %v, trying HS256 fallback", err)
			validationError = err
		}
	}

	// Попытка 2: HS256 fallback (для обычных логин токенов)
	if validationError != nil {
		log.Printf("🔄 [REFRESH-VALIDATE] Trying HS256 validation with auth package")
		claims, err := auth.ValidateRefreshToken(refreshToken, h.config.JWT.RefreshSecret)
		if err != nil {
			log.Printf("❌ [REFRESH-VALIDATE] Both RS256 and HS256 validation failed")
			return c.Status(401).JSON(fiber.Map{
				"error": "Invalid refresh token",
			})
		}
		log.Printf("✅ [REFRESH-VALIDATE] HS256 refresh token validated successfully")
		userID = claims.UserID
		jti = claims.JTI
	}

	log.Printf("✅ [REFRESH-VALIDATE] Final validation successful - UserID: %s, JTI: %s", userID, jti)

	// Initialize session service
	sessionService := services.NewSessionService(h.db.DB, h.cache)

	// Validate session by JTI (checks if active, not revoked, not expired)
	_, err := sessionService.ValidateSession(jti)
	if err != nil {
		// CRITICAL: Session invalid or expired
		// Could be reuse attempt - check if token was already replaced
		var oldSession models.Session
		if findErr := h.db.DB.Where("jti = ?", jti).First(&oldSession).Error; findErr == nil {
			if oldSession.ReplacedByJTI != nil {
				// REUSE DETECTED! Token was already used and replaced
				log.Printf("⚠️ SECURITY: Refresh token reuse detected for user %s, JTI %s", userID, jti)
				// Revoke entire session family
				sessionService.RevokeSessionFamily(oldSession.UserID, jti)
			}
		}

		return c.Status(401).JSON(fiber.Map{
			"error": "Invalid or revoked refresh token",
		})
	}

	// Get user
	var user models.User
	if err := h.db.DB.First(&user, "id = ?", userID).Error; err != nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "User not found",
		})
	}

	// Generate new token pair with new JTI (dual-mode: RS256 if available, HS256 fallback)
	var tokens *auth.TokenPairWithJTI

	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	log.Printf("🔄 [REFRESH-TOKEN-GEN] Starting token refresh for user: %s", user.Email)
	log.Printf("🔄 [REFRESH-TOKEN-GEN] Old JTI: %s", jti)

	if h.jwtConfig != nil {
		// НОВАЯ СИСТЕМА
		log.Printf("✅ [REFRESH-TOKEN-GEN] Using NEW jwtutil system (mode: %s)", h.jwtConfig.Mode)
		jwtTokens, err := jwtutil.GenerateTokenPair(h.jwtConfig, user.ID.String(), user.Email, user.Role, 1)

		if err == nil {
			log.Printf("✅ [REFRESH-TOKEN-GEN] Tokens refreshed successfully!")
			log.Printf("✅ [REFRESH-TOKEN-GEN] New Refresh JTI: %s", jwtTokens.RefreshJTI)

			// Конвертируем в старый формат для совместимости
			tokens = &auth.TokenPairWithJTI{
				TokenPair: &auth.TokenPair{
					AccessToken:  jwtTokens.AccessToken,
					RefreshToken: jwtTokens.RefreshToken,
					ExpiresIn:    jwtTokens.ExpiresIn,
				},
				RefreshJTI: uuid.MustParse(jwtTokens.RefreshJTI),
			}

			// Сохраняем UUIDs в Redis для revocation check
			ctx := context.Background()
			accessTTL := jwtTokens.AccessExpires.Sub(time.Now())
			refreshTTL := jwtTokens.RefreshExpires.Sub(time.Now())

			if err := h.cache.Client.Set(ctx, jwtTokens.AccessUUID, user.ID.String(), accessTTL).Err(); err != nil {
				log.Printf("⚠️  [REFRESH-TOKEN-GEN] Failed to save access UUID to Redis: %v", err)
			}
			if err := h.cache.Client.Set(ctx, jwtTokens.RefreshUUID, user.ID.String(), refreshTTL).Err(); err != nil {
				log.Printf("⚠️  [REFRESH-TOKEN-GEN] Failed to save refresh UUID to Redis: %v", err)
			}
		}
	} else if h.rs256Signer != nil {
		// СТАРАЯ RS256 СИСТЕМА (fallback)
		log.Printf("⚠️  [REFRESH-TOKEN-GEN] Using OLD RS256 system (fallback)")
		tokens, err = h.rs256Signer.GenerateTokenPairRS256(
			user.ID,
			user.Username,
			user.Email,
			user.Role,
			1, // tokenVersion (default)
			h.config.JWT.AccessExpiry,
			h.config.JWT.RefreshExpiry,
		)

	} else {
		// HS256 fallback (совсем старая система)
		log.Printf("⚠️  [REFRESH-TOKEN-GEN] Using HS256 fallback")
		tokens, err = auth.GenerateTokenPair(
			user.ID,
			user.Username,
			user.Email,
			user.Role,
			h.config.JWT.AccessSecret,
			h.config.JWT.RefreshSecret,
			h.config.JWT.AccessExpiry,
			h.config.JWT.RefreshExpiry,
			h.config.JWT.Issuer,   // NEW: добавляем issuer
			h.config.JWT.Audience, // NEW: добавляем audience
		)
	}

	if err != nil {
		log.Printf("❌ [REFRESH-TOKEN-GEN] Token generation failed: %v", err)
		log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to generate tokens",
		})
	}

	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	// Rotate refresh token (mark old as replaced, create new session)
	newTokenHash, _ := utils.HashPassword(tokens.RefreshToken)
	newExpiresAt := time.Now().Add(time.Duration(h.config.JWT.RefreshExpiry) * 24 * time.Hour)

	if err := sessionService.RotateRefreshToken(jti, tokens.RefreshJTI, newTokenHash, newExpiresAt); err != nil {
		log.Printf("Failed to rotate refresh token: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to refresh session",
		})
	}

	// Update last active
	now := time.Now()
	user.LastActiveAt = &now
	h.db.DB.Save(&user)

	// CRITICAL FIX: Cookie configuration for development (cross-origin)
	var cookieSameSite string
	var cookieSecure bool
	
	if h.config.Server.Env == "production" || 
		h.config.Server.Env == "staging" || 
		h.config.Server.Env == "prod" {
		cookieSameSite = "None"
		cookieSecure = true
	} else {
		// Development: no SameSite for cross-origin compatibility
		cookieSameSite = ""
		cookieSecure = false
	}

	log.Printf("🍪 [REFRESH-COOKIE] Setting refresh_token cookie (SameSite=%s, Secure=%v)", 
		cookieSameSite, cookieSecure)

	// НЕ КЛАДЕМ access_token в cookie - RS256 токены слишком большие!
	// Возвращаем access_token в JSON, клиент будет использовать Authorization header
	// Обновляем только refresh_token в cookie
	c.Cookie(&fiber.Cookie{
		Name:     "refresh_token",
		Value:    tokens.RefreshToken,
		HTTPOnly: true,
		Secure:   cookieSecure,
		SameSite: cookieSameSite,
		MaxAge:   86400 * h.config.JWT.RefreshExpiry,
		Path:     "/",
	})

	log.Printf("✅ [REFRESH] Token refreshed - access_token in JSON, refresh_token in cookie")

	// Возвращаем access_token в JSON (клиент сохранит в sessionStorage/memory)
	return c.JSON(fiber.Map{
		"access_token": tokens.AccessToken,
		"token_type":   "Bearer",
		"expires_in":   tokens.ExpiresIn,
	})
}

// VerifyEmail handles email verification
// POST /api/auth/verify/email
func (h *AuthHandler) VerifyEmail(c *fiber.Ctx) error {
	// EVFIX5: Build marker + ensure user reload after DB update
	const emailVerifyBuildTag = "EVFIX5_20251221_1912"
	c.Set("X-Email-Verify-Build", emailVerifyBuildTag)
	log.Printf("🧪 [EVFIX5] VerifyEmail ENTER tag=%s pid=%d", emailVerifyBuildTag, os.Getpid())
	
	type VerifyRequest struct {
		Email string `json:"email" validate:"required,email"`
		Code  string `json:"code" validate:"required,len=6"`
	}

	var req VerifyRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Find user by email
	var user models.User
	if err := h.db.DB.Where("email = ?", req.Email).First(&user).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{
			"error": "User not found",
		})
	}

	// Verify code
	log.Printf("📧 [EMAIL_VERIFY] Verifying code for user: %s", user.Email)
	log.Printf("📧 [EMAIL_VERIFY] Code provided: %s", req.Code)

	securityService := services.NewSecurityService(h.db.DB, h.cache)
	valid, err := securityService.VerifyCode(user.ID, req.Code, models.VerificationTypeEmail)
	if err != nil || !valid {
		log.Printf("❌ [EMAIL_VERIFY] Invalid/expired code for %s: %v", user.Email, err)
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid or expired verification code",
		})
	}
	log.Printf("✅ [EMAIL_VERIFY] Code verified successfully for: %s", user.Email)

	// EVFIX5: Log DB fingerprint from backend
	var dbInfo struct {
		Database string
		Host     string
		Port     int
	}
	h.db.DB.Raw("SELECT current_database() as database, inet_server_addr() as host, inet_server_port() as port").Scan(&dbInfo)
	log.Printf("🧪 [EVFIX5] DB FINGERPRINT: database=%s host=%s port=%d", dbInfo.Database, dbInfo.Host, dbInfo.Port)
	log.Printf("🧪 [EVFIX5] Updating email verification for: %s id=%s", user.Email, user.ID)
	
	// Direct UPDATE without transaction (simpler, less failure points)
	res := h.db.DB.Exec("UPDATE users SET is_email_verified = TRUE WHERE id = ?", user.ID)
	if res.Error != nil {
		log.Printf("❌ [EVFIX5] UPDATE failed email=%s id=%v err=%v", user.Email, user.ID, res.Error)
		return c.Status(500).JSON(fiber.Map{"error": "Failed to update email verification status"})
	}
	if res.RowsAffected != 1 {
		log.Printf("❌ [EVFIX5] UPDATE rows=%d (expected 1) email=%s id=%v", res.RowsAffected, user.Email, user.ID)
		return c.Status(500).JSON(fiber.Map{"error": "Failed to update email verification status"})
	}
	log.Printf("✅ [EVFIX5] SQL UPDATE ok rows=%d", res.RowsAffected)

	// CRITICAL: Readback to verify DB state (raw SQL to avoid GORM cache)
	var verified bool
	if err := h.db.DB.Raw("SELECT is_email_verified FROM users WHERE id = ?", user.ID).Scan(&verified).Error; err != nil {
		log.Printf("❌ [EVFIX5] READBACK failed email=%s id=%v err=%v", user.Email, user.ID, err)
		return c.Status(500).JSON(fiber.Map{"error": "Failed to verify email verification status"})
	}
	log.Printf("✅ [EVFIX5] READBACK verified=%v for email=%s db=%s", verified, user.Email, dbInfo.Database)
	
	// Sanity check
	if !verified {
		log.Printf("❌ [EVFIX5] CONTRADICTION! DB readback shows FALSE after UPDATE", user.Email)
		return c.Status(500).JSON(fiber.Map{"error": "Email verification failed - DB inconsistency"})
	}

	// CRITICAL FIX: Update user object with DB value (don't use cached value!)
	user.IsEmailVerified = verified
	log.Printf("✅ [EVFIX5] User object updated with DB value: is_email_verified=%v", user.IsEmailVerified)

	// Revoke all existing sessions for this user (clean slate after verification)
	sessionService := services.NewSessionService(h.db.DB, h.cache)
	sessionService.RevokeAllSessions(user.ID)
	log.Printf("📧 [EMAIL_VERIFY] Revoked all old sessions for user: %s", user.Email)

	// Generate tokens after successful verification (dual-mode: RS256 if available, HS256 fallback)
	var tokens *auth.TokenPairWithJTI

	if h.rs256Signer != nil {
		// RS256 mode
		log.Printf("🔐 [EMAIL_VERIFY] Generating RS256 tokens for user: %s", user.Email)
		tokens, err = h.rs256Signer.GenerateTokenPairRS256(
			user.ID,
			user.Username,
			user.Email,
			user.Role,
			1, // tokenVersion (default)
			h.config.JWT.AccessExpiry,
			h.config.JWT.RefreshExpiry,
		)
	} else {
		// HS256 fallback
		log.Printf("🔐 [EMAIL_VERIFY] Generating HS256 tokens for user: %s", user.Email)
		tokens, err = auth.GenerateTokenPair(
			user.ID,
			user.Username,
			user.Email,
			user.Role,
			h.config.JWT.AccessSecret,
			h.config.JWT.RefreshSecret,
			h.config.JWT.AccessExpiry,
			h.config.JWT.RefreshExpiry,
			h.config.JWT.Issuer,   // NEW: добавляем issuer
			h.config.JWT.Audience, // NEW: добавляем audience
		)
	}

	if err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to generate tokens",
		})
	}

	// Create NEW session (after revoking old ones)
	refreshTokenHash, _ := utils.HashPassword(tokens.RefreshToken)
	expiresAt := time.Now().Add(time.Duration(h.config.JWT.RefreshExpiry) * 24 * time.Hour)

	session, err := sessionService.CreateSession(user.ID, c, refreshTokenHash, tokens.RefreshJTI, expiresAt)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to create session",
		})
	}

	// Update last active
	now := time.Now()
	user.LastActiveAt = &now
	h.db.DB.Save(&user)

	// Determine SameSite based on environment (same logic as OAuth)
	var cookieSameSite string
	if h.config.Server.Env == "production" ||
		h.config.Server.Env == "staging" ||
		h.config.Server.Env == "prod" {
		cookieSameSite = "None"
	} else {
		cookieSameSite = "Lax"
	}

	// НЕ кладём access_token в cookie - RS256 токены слишком большие (431 error)!
	// access_token возвращается в JSON, клиент сохранит в sessionStorage
	// Устанавливаем только refresh_token в cookie
	c.Cookie(&fiber.Cookie{
		Name:     "refresh_token",
		Value:    tokens.RefreshToken,
		HTTPOnly: true,
		Secure:   h.config.Server.Env == "production",
		SameSite: cookieSameSite,
		MaxAge:   86400 * h.config.JWT.RefreshExpiry,
		Path:     "/",
	})

	log.Printf("✅ [EMAIL_VERIFY] Refresh cookie set successfully for user: %s", user.Email)

	// Return tokens (also in JSON for backward compatibility)
	return c.JSON(fiber.Map{
		"user":         user.ToMe(),
		"access_token": tokens.AccessToken,
		"token_type":   "Bearer",
		"expires_in":   tokens.ExpiresIn,
		"session_id":   session.ID,
		"message":      "Email verified successfully",
	})
}

// RequestPasswordReset initiates password reset process (LINK-BASED)
// POST /api/auth/password/reset
func (h *AuthHandler) RequestPasswordReset(c *fiber.Ctx) error {
	type ResetRequest struct {
		Email string `json:"email" validate:"required,email"`
	}

	var req ResetRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Find user
	var user models.User
	if err := h.db.DB.Where("email = ?", req.Email).First(&user).Error; err != nil {
		// SECURITY: Don't reveal if email exists - always return 200
		log.Printf("🔑 [PASSWORD_RESET_LINK] Email not found: %s (returning success to prevent email enumeration)", req.Email)
		return c.JSON(fiber.Map{
			"message": "If the email exists, a reset link has been sent",
		})
	}

	// Generate secure random token (32 bytes = 256 bits)
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		log.Printf("❌ [PASSWORD_RESET_LINK] Failed to generate random token: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to generate reset token",
		})
	}
	
	// Encode to base64url (URL-safe, no padding) - results in ~43 chars
	rawToken := base64.RawURLEncoding.EncodeToString(tokenBytes)
	log.Printf("🔑 [PASSWORD_RESET_LINK] Generated token for user %s (length: %d)", user.ID, len(rawToken))

	// Hash token with SHA256 for DB storage (security: only hash is stored)
	tokenHash := sha256.Sum256([]byte(rawToken))
	tokenHashHex := hex.EncodeToString(tokenHash[:])
	log.Printf("🔑 [PASSWORD_RESET_LINK] Token hash for DB: %s (first 16 chars)", tokenHashHex[:16])

	// Store hashed token in verification_codes table
	expiresAt := time.Now().Add(30 * time.Minute) // 30 minutes expiry
	verificationCode := models.VerificationCode{
		UserID:    user.ID,
		Code:      tokenHashHex, // Store HASH, not raw token
		Type:      models.VerificationTypePasswordReset,
		Method:    models.VerificationMethodEmail,
		Used:      false,
		ExpiresAt: expiresAt,
	}

	if err := h.db.DB.Create(&verificationCode).Error; err != nil {
		log.Printf("❌ [PASSWORD_RESET_LINK] Failed to save token hash: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to initiate password reset",
		})
	}

	log.Printf("✅ [PASSWORD_RESET_LINK] Token hash saved to DB, expires at: %v", expiresAt)

	// Build reset link with RAW token (sent via email, not stored)
	frontendURL := os.Getenv("FRONTEND_URL")
	if frontendURL == "" {
		frontendURL = "http://localhost:5173" // Development default
	}
	resetLink := fmt.Sprintf("%s/reset-password?token=%s", frontendURL, rawToken)
	
	log.Printf("🔑 [PASSWORD_RESET_LINK] Reset link generated for: %s", user.Email)
	log.Printf("🔑 [PASSWORD_RESET_LINK] Frontend URL: %s", frontendURL)
	// SECURITY: Do NOT log full reset link or raw token!

	// Send password reset link via email
	if h.emailClient != nil {
		if err := h.emailClient.SendPasswordResetLink(user.Email, resetLink); err != nil {
			log.Printf("❌ [PASSWORD_RESET_LINK] Failed to send email to %s: %v", user.Email, err)
			// Don't fail the request - user already got success message
		} else {
			log.Printf("✅ [PASSWORD_RESET_LINK] Email with reset link sent successfully to: %s", user.Email)
		}
	} else {
		log.Printf("⚠️ [PASSWORD_RESET_LINK] Email client not configured")
	}

	// SECURITY: Always return same message (don't reveal if email exists)
	return c.JSON(fiber.Map{
		"message": "If the email exists, a reset link has been sent",
	})
}

// ResetPassword completes password reset process (TOKEN-BASED)
// POST /api/auth/password/reset/confirm
func (h *AuthHandler) ResetPassword(c *fiber.Ctx) error {
	type ResetConfirmRequest struct {
		Token       string `json:"token" validate:"required"`
		NewPassword string `json:"new_password" validate:"required,min=8"`
	}

	var req ResetConfirmRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	log.Printf("🔑 [PASSWORD_RESET_CONFIRM] Reset attempt with token (length: %d)", len(req.Token))

	// Validate password strength
	if valid, msg := utils.ValidatePassword(req.NewPassword); !valid {
		return c.Status(400).JSON(fiber.Map{
			"error": msg,
		})
	}

	// Hash incoming token to compare with DB
	tokenHash := sha256.Sum256([]byte(req.Token))
	tokenHashHex := hex.EncodeToString(tokenHash[:])
	log.Printf("🔑 [PASSWORD_RESET_CONFIRM] Token hash: %s (first 16 chars)", tokenHashHex[:16])

	// Find verification code by hash
	var verificationCode models.VerificationCode
	err := h.db.DB.Where(
		"code = ? AND type = ? AND used = ? AND expires_at > ?",
		tokenHashHex,
		models.VerificationTypePasswordReset,
		false,
		time.Now(),
	).First(&verificationCode).Error

	if err != nil {
		if err == gorm.ErrRecordNotFound {
			log.Printf("❌ [PASSWORD_RESET_CONFIRM] Token not found or expired")
		} else {
			log.Printf("❌ [PASSWORD_RESET_CONFIRM] Database error: %v", err)
		}
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid or expired reset token",
		})
	}

	log.Printf("✅ [PASSWORD_RESET_CONFIRM] Token verified for user: %s", verificationCode.UserID)

	// Get user
	var user models.User
	if err := h.db.DB.First(&user, "id = ?", verificationCode.UserID).Error; err != nil {
		log.Printf("❌ [PASSWORD_RESET_CONFIRM] User not found: %v", err)
		return c.Status(404).JSON(fiber.Map{
			"error": "User not found",
		})
	}

	log.Printf("🔑 [PASSWORD_RESET_CONFIRM] Resetting password for: %s", user.Email)

	// Hash new password
	hashedPassword, err := utils.HashPassword(req.NewPassword)
	if err != nil {
		log.Printf("❌ [PASSWORD_RESET_CONFIRM] Failed to hash password: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to process password",
		})
	}

	// Update password in transaction
	tx := h.db.DB.Begin()
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	// Update password
	if err := tx.Model(&user).Updates(map[string]interface{}{
		"password": hashedPassword,
	}).Error; err != nil {
		tx.Rollback()
		log.Printf("❌ [PASSWORD_RESET_CONFIRM] Failed to update password: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to update password",
		})
	}

	// Mark token as used (single-use)
	if err := tx.Model(&verificationCode).Update("used", true).Error; err != nil {
		tx.Rollback()
		log.Printf("❌ [PASSWORD_RESET_CONFIRM] Failed to mark token as used: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to complete password reset",
		})
	}

	if err := tx.Commit().Error; err != nil {
		log.Printf("❌ [PASSWORD_RESET_CONFIRM] Transaction commit failed: %v", err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to complete password reset",
		})
	}

	log.Printf("✅ [PASSWORD_RESET_CONFIRM] Password updated successfully")

	// Revoke ALL sessions for security
	sessionService := services.NewSessionService(h.db.DB, h.cache)
	sessionService.RevokeAllSessions(user.ID)
	log.Printf("✅ [PASSWORD_RESET_CONFIRM] All sessions revoked for: %s", user.Email)

	// Send password changed notification email
	if h.emailClient != nil {
		if err := h.emailClient.SendPasswordChangedNotification(user.Email); err != nil {
			log.Printf("⚠️  [PASSWORD_RESET_CONFIRM] Failed to send notification email to %s: %v", user.Email, err)
			// Don't fail the request - password is already changed
		} else {
			log.Printf("✅ [PASSWORD_RESET_CONFIRM] Notification email sent to: %s", user.Email)
		}
	}

	log.Printf("✅ [PASSWORD_RESET_CONFIRM] Password reset completed for: %s", user.Email)

	return c.JSON(fiber.Map{
		"message": "Password reset successfully. All sessions have been logged out.",
	})
}

// GetSessions returns all active sessions for the authenticated user
// GET /api/auth/sessions
func (h *AuthHandler) GetSessions(c *fiber.Ctx) error {
	// Get user from context
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// Handle both string and uuid.UUID types for userID (middleware may set either)
	var userUUID uuid.UUID
	var parseErr error
	
	switch v := userID.(type) {
	case uuid.UUID:
		userUUID = v
		log.Printf("📡 [GET_SESSIONS] Request from user (uuid.UUID): %s", userUUID)
	case string:
		userUUID, parseErr = uuid.Parse(v)
		if parseErr != nil {
			log.Printf("❌ [GET_SESSIONS] Failed to parse userID string '%s': %v", v, parseErr)
			return c.Status(401).JSON(fiber.Map{
				"error": "Invalid user ID format",
			})
		}
		log.Printf("📡 [GET_SESSIONS] Request from user (string parsed): %s", userUUID)
	default:
		log.Printf("❌ [GET_SESSIONS] Unexpected userID type: %T", v)
		return c.Status(401).JSON(fiber.Map{
			"error": "Invalid user ID type",
		})
	}

	// Get session ID from context (set by JWT middleware)
	currentSessionID := c.Locals("sessionID")
	log.Printf("📡 [GET_SESSIONS] Current session ID: %v", currentSessionID)

	// Get all active sessions
	sessionService := services.NewSessionService(h.db.DB, h.cache)
	sessions, err := sessionService.GetActiveSessions(userUUID)
	if err != nil {
		log.Printf("❌ [GET_SESSIONS] Database error: %v", err)
		
		// Return empty array for table/column issues to prevent UI crashes
		// This handles cases where DB schema is not fully migrated
		log.Printf("⚠️ [GET_SESSIONS] Returning empty sessions array due to DB error")
		return c.JSON(fiber.Map{
			"sessions": []models.Session{},
		})
	}

	log.Printf("📡 [GET_SESSIONS] Found %d sessions in database", len(sessions))
	for i, s := range sessions {
		log.Printf("📡 [GET_SESSIONS] Session %d: ID=%s, Browser=%s, OS=%s, IP=%s, ExpiresAt=%v, IsActive=%v",
			i+1, s.ID, s.Browser, s.OS, s.IPAddress, s.ExpiresAt, s.IsActive)
	}

	// Mark current session - handle both uuid.UUID and string types
	var currentSessionUUID uuid.UUID
	if currentSessionID != nil {
		switch v := currentSessionID.(type) {
		case uuid.UUID:
			currentSessionUUID = v
			log.Printf("📡 [GET_SESSIONS] Current session is uuid.UUID: %s", currentSessionUUID)
		case string:
			parsed, err := uuid.Parse(v)
			if err == nil {
				currentSessionUUID = parsed
				log.Printf("📡 [GET_SESSIONS] Current session parsed from string: %s", currentSessionUUID)
			} else {
				log.Printf("⚠️ [GET_SESSIONS] Failed to parse session ID string: %v", err)
			}
		default:
			log.Printf("⚠️ [GET_SESSIONS] Unexpected sessionID type: %T", v)
		}
	}

	// Mark the current session
	for i := range sessions {
		sessions[i].IsCurrent = (sessions[i].ID == currentSessionUUID)
	}

	log.Printf("✅ [GET_SESSIONS] Returning %d sessions to client", len(sessions))

	return c.JSON(fiber.Map{
		"sessions": sessions,
	})
}

// RevokeSession revokes a specific session
// DELETE /api/auth/sessions/:sessionId
func (h *AuthHandler) RevokeSession(c *fiber.Ctx) error {
	sessionID := c.Params("sessionId")
	if sessionID == "" {
		return c.Status(400).JSON(fiber.Map{
			"error": "Session ID required",
		})
	}

	// Get user from context
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// Parse session ID
	id, err := uuid.Parse(sessionID)
	if err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid session ID",
		})
	}

	// Verify session belongs to user
	var session models.Session
	if err := h.db.DB.Where("id = ? AND user_id = ?", id, userID).First(&session).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{
			"error": "Session not found",
		})
	}

	// Revoke session
	h.db.DB.Delete(&session)

	return c.JSON(fiber.Map{
		"message": "Session revoked successfully",
	})
}

// Get2FASettings returns current 2FA settings for user
// GET /api/auth/2fa/settings
func (h *AuthHandler) Get2FASettings(c *fiber.Ctx) error {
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

	return c.JSON(fiber.Map{
		"is_2fa_enabled":      user.Is2FAEnabled,
		"verification_method": user.VerificationMethod,
		"backup_email":        user.BackupEmail,
		"backup_phone":        user.BackupPhone,
		"is_email_verified":   user.IsEmailVerified,
		"is_phone_verified":   user.IsPhoneVerified,
	})
}

// Enable2FA enables two-factor authentication
// POST /api/auth/2fa/enable
func (h *AuthHandler) Enable2FA(c *fiber.Ctx) error {
	type Enable2FARequest struct {
		Method   string `json:"method" validate:"required,oneof=email sms"`
		Password string `json:"password" validate:"required"`
	}

	var req Enable2FARequest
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
	if !utils.CheckPassword(req.Password, user.Password) {
		return c.Status(401).JSON(fiber.Map{
			"error": "Invalid password",
		})
	}

	// Check if email/phone is verified based on method
	if req.Method == "email" && !user.IsEmailVerified {
		return c.Status(400).JSON(fiber.Map{
			"error": "Please verify your email first",
		})
	}
	if req.Method == "sms" && !user.IsPhoneVerified {
		return c.Status(400).JSON(fiber.Map{
			"error": "Please verify your phone number first",
		})
	}

	// Generate verification code to confirm 2FA setup
	securityService := services.NewSecurityService(h.db.DB, h.cache)
	code, err := securityService.GenerateVerificationCode(
		user.ID,
		models.VerificationType2FA,
		models.VerificationMethod(req.Method),
	)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to generate verification code",
		})
	}

	// Send verification code via email if method is email
	if req.Method == "email" && h.emailClient != nil {
		if err := h.emailClient.Send2FAEmail(user.Email, code.Code); err != nil {
			log.Printf("Failed to send 2FA setup email: %v", err)
		}
	}

	return c.JSON(fiber.Map{
		"message": "Verification code sent. Please confirm to enable 2FA",
		"method":  req.Method,
	})
}

// Confirm2FA confirms and enables 2FA after verification
// POST /api/auth/2fa/confirm
func (h *AuthHandler) Confirm2FA(c *fiber.Ctx) error {
	type Confirm2FARequest struct {
		Code   string `json:"code" validate:"required,len=6"`
		Method string `json:"method" validate:"required,oneof=email sms"`
	}

	var req Confirm2FARequest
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

	// Verify code
	securityService := services.NewSecurityService(h.db.DB, h.cache)
	valid, err := securityService.VerifyCode(userID.(uuid.UUID), req.Code, models.VerificationType2FA)
	if err != nil || !valid {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid or expired verification code",
		})
	}

	// Enable 2FA for user
	h.db.DB.Table("users").Where("id = ?", userID).Updates(map[string]interface{}{
		"is_2fa_enabled":      true,
		"verification_method": req.Method,
	})

	// Generate backup codes (optional, for future implementation)
	// backupCodes := generateBackupCodes()

	return c.JSON(fiber.Map{
		"message": "2FA enabled successfully",
		"method":  req.Method,
		// "backup_codes": backupCodes, // For future implementation
	})
}

// Disable2FA disables two-factor authentication
// POST /api/auth/2fa/disable
func (h *AuthHandler) Disable2FA(c *fiber.Ctx) error {
	type Disable2FARequest struct {
		Password string `json:"password" validate:"required"`
	}

	var req Disable2FARequest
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
	if !utils.CheckPassword(req.Password, user.Password) {
		return c.Status(401).JSON(fiber.Map{
			"error": "Invalid password",
		})
	}

	// Disable 2FA
	h.db.DB.Table("users").Where("id = ?", user.ID).Updates(map[string]interface{}{
		"is_2fa_enabled": false,
	})

	return c.JSON(fiber.Map{
		"message": "2FA disabled successfully",
	})
}

// UpdateBackupContact updates backup email for recovery
// POST /api/auth/backup-contact
func (h *AuthHandler) UpdateBackupContact(c *fiber.Ctx) error {
	type UpdateBackupRequest struct {
		BackupEmail string `json:"backup_email"`
	}

	var req UpdateBackupRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Get user from context (already authenticated via JWT)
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

	// Validate and update backup email
	if req.BackupEmail != "" {
		if !utils.ValidateEmail(req.BackupEmail) {
			return c.Status(400).JSON(fiber.Map{
				"error": "Invalid email format",
			})
		}
		h.db.DB.Table("users").Where("id = ?", user.ID).Update("backup_email", req.BackupEmail)
		log.Printf("✅ [BACKUP_EMAIL] Updated backup email for user %s to: %s", user.Email, req.BackupEmail)
	} else {
		// Allow clearing backup email by sending empty string
		h.db.DB.Table("users").Where("id = ?", user.ID).Update("backup_email", "")
		log.Printf("✅ [BACKUP_EMAIL] Cleared backup email for user %s", user.Email)
	}

	return c.JSON(fiber.Map{
		"message":      "Backup contact updated successfully",
		"backup_email": req.BackupEmail,
	})
}

// RequestAccountDeletion initiates soft delete process
// POST /api/auth/delete-account
func (h *AuthHandler) RequestAccountDeletion(c *fiber.Ctx) error {
	type DeleteRequest struct {
		Password string `json:"password" validate:"required"`
		Reason   string `json:"reason,omitempty"`
	}

	var req DeleteRequest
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
	if !utils.CheckPassword(req.Password, user.Password) {
		return c.Status(401).JSON(fiber.Map{
			"error": "Invalid password",
		})
	}

	// Mark account for deletion (soft delete)
	now := time.Now()
	h.db.DB.Table("users").Where("id = ?", user.ID).Updates(map[string]interface{}{
		"is_deleted":            true,
		"deletion_requested_at": now,
	})

	// Revoke all sessions
	sessionService := services.NewSessionService(h.db.DB, h.cache)
	sessionService.RevokeAllSessions(user.ID)

	// TODO: Schedule permanent deletion after grace period (30 days)
	// TODO: Send confirmation email

	return c.JSON(fiber.Map{
		"message":       "Account marked for deletion. You have 30 days to restore it.",
		"deletion_date": now.Add(30 * 24 * time.Hour),
	})
}

// ReauthPassword verifies user's password for sensitive operations (like enabling 2FA)
// POST /api/auth/reauth/password
func (h *AuthHandler) ReauthPassword(c *fiber.Ctx) error {
	type ReauthRequest struct {
		CurrentPassword string `json:"current_password" validate:"required"`
	}

	var req ReauthRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Get user from context (already authenticated via JWT)
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// Get user from database
	var user models.User
	if err := h.db.DB.First(&user, "id = ?", userID).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{
			"error": "User not found",
		})
	}

	// Verify password
	if !utils.CheckPassword(req.CurrentPassword, user.Password) {
		log.Printf("❌ [REAUTH] Invalid password for user: %s", user.Email)
		return c.Status(401).JSON(fiber.Map{
			"error": "Invalid password",
			"code":  "INVALID_PASSWORD",
		})
	}

	log.Printf("✅ [REAUTH] Password verified for user: %s", user.Email)

	return c.JSON(fiber.Map{
		"success": true,
		"message": "Password verified successfully",
	})
}

// ResendVerificationEmail resends verification email to user
// POST /api/auth/resend-verification
func (h *AuthHandler) ResendVerificationEmail(c *fiber.Ctx) error {
	type ResendRequest struct {
		Type string `json:"type" validate:"required,oneof=email password_reset 2fa"`
	}

	var req ResendRequest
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

	// Determine verification type
	var verificationType models.VerificationType
	var emailMethod func(string, string) error

	switch req.Type {
	case "email":
		verificationType = models.VerificationTypeEmail
		emailMethod = h.emailClient.SendVerificationEmail
	case "password_reset":
		verificationType = models.VerificationTypePasswordReset
		emailMethod = h.emailClient.SendPasswordResetEmail
	case "2fa":
		verificationType = models.VerificationType2FA
		emailMethod = h.emailClient.Send2FAEmail
	default:
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid verification type",
		})
	}

	// Generate new verification code
	log.Printf("🔄 [RESEND] Generating new %s code for user: %s", req.Type, user.Email)

	securityService := services.NewSecurityService(h.db.DB, h.cache)
	code, err := securityService.GenerateVerificationCode(
		user.ID,
		verificationType,
		models.VerificationMethodEmail,
	)
	if err != nil {
		log.Printf("❌ [RESEND] Failed to generate code for %s: %v", user.Email, err)
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to generate verification code",
		})
	}
	log.Printf("🔄 [RESEND] Generated new code %s for user %s", code.Code, user.Email)

	// Send email if client is configured
	if h.emailClient != nil {
		log.Printf("📧 [RESEND] Sending %s email to: %s", req.Type, user.Email)
		if err := emailMethod(user.Email, code.Code); err != nil {
			log.Printf("❌ [RESEND] Failed to send %s email to %s: %v", req.Type, user.Email, err)
			return c.Status(500).JSON(fiber.Map{
				"error": "Failed to send verification email",
			})
		}
		log.Printf("✅ [RESEND] %s email sent successfully to: %s", req.Type, user.Email)
	} else {
		log.Printf("❌ [RESEND] Email service not configured")
		return c.Status(500).JSON(fiber.Map{
			"error": "Email service not configured",
		})
	}

	return c.JSON(fiber.Map{
		"message": "Verification code sent successfully",
	})
}
