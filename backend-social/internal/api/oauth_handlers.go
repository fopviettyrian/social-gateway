package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"time"

	"custom-backend/configs"
	"custom-backend/internal/auth"
	"custom-backend/internal/cache"
	"custom-backend/internal/database"
	"custom-backend/internal/jwtutil"
	"custom-backend/internal/models"
	"custom-backend/internal/oauth"
	"custom-backend/internal/services"
	"custom-backend/pkg/monitoring"
	"custom-backend/pkg/utils"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"gorm.io/gorm"
)

type OAuthHandler struct {
	db               *database.Database
	cache            *cache.Cache
	config           *configs.Config
	googleOAuth      *oauth2.Config
	appleService     *oauth.AppleService
	jwtConfig        *jwtutil.Config
	telegramNotifier *monitoring.TelegramNotifier
}

func NewOAuthHandler(db *database.Database, cache *cache.Cache, config *configs.Config, telegramNotifier *monitoring.TelegramNotifier) *OAuthHandler {
	handler := &OAuthHandler{
		db:               db,
		cache:            cache,
		config:           config,
		telegramNotifier: telegramNotifier,
	}

	// Initialize JWT util
	jwtCfg, err := jwtutil.LoadFromEnv()
	if err != nil {
		log.Printf("⚠️  [OAUTH] Failed to load jwtutil config: %v", err)
		log.Printf("⚠️  [OAUTH] Will use old JWT system as fallback")
	} else {
		handler.jwtConfig = jwtCfg
		log.Printf("✅ [OAUTH] JWT util initialized (mode: %s)", jwtCfg.Mode)
	}

	// Initialize Google OAuth with OIDC scopes
	if config.OAuth.Google.ClientID != "" {
		handler.googleOAuth = &oauth2.Config{
			ClientID:     config.OAuth.Google.ClientID,
			ClientSecret: config.OAuth.Google.ClientSecret,
			RedirectURL:  config.OAuth.Google.RedirectURL,
			Scopes: []string{
				"openid",
				"email",
				"profile",
			},
			Endpoint: google.Endpoint,
		}
		log.Printf("✅ Google OAuth configured (OIDC): ClientID=%s", config.OAuth.Google.ClientID[:6]+"...")
	} else {
		log.Printf("⚠️ Google OAuth not configured - missing CLIENT_ID")
	}

	// Initialize Apple OAuth Service
	if config.OAuth.Apple.ClientID != "" && config.OAuth.Apple.TeamID != "" && config.OAuth.Apple.KeyID != "" {
		appleService, err := oauth.NewAppleService(config.OAuth.Apple)
		if err != nil {
			log.Printf("❌ Failed to initialize Apple OAuth Service: %v", err)
		} else {
			handler.appleService = appleService
			log.Printf("✅ Apple OAuth configured: ClientID=%s, TeamID=%s",
				config.OAuth.Apple.ClientID, config.OAuth.Apple.TeamID)
		}
	} else {
		log.Printf("⚠️ Apple OAuth not configured - missing credentials")
	}

	return handler
}

// GoogleUser represents Google user info
type GoogleUser struct {
	ID            string `json:"sub"` // Google uses "sub" for user ID in OIDC
	Email         string `json:"email"`
	VerifiedEmail bool   `json:"verified_email"`
	Name          string `json:"name"`
	GivenName     string `json:"given_name"`
	FamilyName    string `json:"family_name"`
	Picture       string `json:"picture"`
	HD            string `json:"hd,omitempty"` // Hosted domain for G Suite accounts
}

// generateState creates a random state token for OAuth
func generateState() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.URLEncoding.EncodeToString(b)
}

// generateNonce creates a random nonce for Apple OAuth
func generateNonce() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.URLEncoding.EncodeToString(b)
}

// getFrontendURL returns the appropriate frontend URL based on environment
func (h *OAuthHandler) getFrontendURL() string {
	if h.config.Server.Env == "production" {
		return "https://social.tyriantrade.com"
	}
	return "http://localhost:5173"
}

// GoogleLogin initiates Google OAuth flow
// GET /api/auth/google
func (h *OAuthHandler) GoogleLogin(c *fiber.Ctx) error {
	if h.googleOAuth == nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Google OAuth not configured",
		})
	}

	// Generate state token
	state := generateState()

	// Store state in cache with 10 minute expiration
	h.cache.Set(fmt.Sprintf("oauth_state:%s", state), "google", 10*time.Minute)

	// Generate OAuth URL
	url := h.googleOAuth.AuthCodeURL(state, oauth2.AccessTypeOffline)

	return c.JSON(fiber.Map{
		"url": url,
	})
}

// GoogleCallback handles Google OAuth callback
// GET /api/auth/google/callback
func (h *OAuthHandler) GoogleCallback(c *fiber.Ctx) (err error) {
	// Panic recovery for debugging
	defer func() {
		if r := recover(); r != nil {
			log.Printf("🔥 PANIC in GoogleCallback: %v", r)
			// REDIRECT to frontend with error instead of returning JSON
			frontendURL := h.getFrontendURL()
			c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Internal server error"))
		}
	}()

	log.Printf("=== Google OAuth Callback Started ===")
	log.Printf("Request URL: %s", c.OriginalURL())
	log.Printf("Query params: %v", c.Queries())

	frontendURL := h.getFrontendURL()

	if h.googleOAuth == nil {
		log.Printf("ERROR: Google OAuth not configured")
		return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Google OAuth not configured"))
	}

	// Get code and state from query params
	code := c.Query("code")
	state := c.Query("state")
	errorParam := c.Query("error")

	// Check for OAuth error
	if errorParam != "" {
		errorDesc := c.Query("error_description", "Unknown error")
		log.Printf("ERROR: OAuth provider returned error: %s - %s", errorParam, errorDesc)
		return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, fmt.Sprintf("Google OAuth error: %s", errorDesc)))
	}

	log.Printf("Code present: %v, State present: %v", code != "", state != "")

	if code == "" || state == "" {
		log.Printf("ERROR: Missing code or state - code: %v, state: %v", code != "", state != "")
		return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Missing code or state parameter"))
	}

	// Verify state
	cachedProvider, found := h.cache.Get(fmt.Sprintf("oauth_state:%s", state))
	log.Printf("State verification - found: %v, provider: %s", found, cachedProvider)

	if !found || cachedProvider != "google" {
		log.Printf("ERROR: Invalid state - expected 'google', got '%s'", cachedProvider)
		return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Invalid state parameter"))
	}

	// Delete used state
	h.cache.Delete(fmt.Sprintf("oauth_state:%s", state))
	log.Printf("State deleted from cache")

	// Exchange code for token
	log.Printf("Exchanging code for token...")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	token, err := h.googleOAuth.Exchange(ctx, code)
	if err != nil {
		log.Printf("ERROR: Failed to exchange token: %v", err)
		return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Failed to exchange authorization code"))
	}
	log.Printf("Token exchange successful, AccessToken present: %v", token.AccessToken != "")

	// Check if token is nil
	if token == nil || token.AccessToken == "" {
		log.Printf("ERROR: Received invalid token after exchange")
		return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Empty token from provider"))
	}

	// Get user info
	log.Printf("Creating OAuth client with received token...")
	client := h.googleOAuth.Client(context.Background(), token)

	// Use OIDC endpoint for better reliability
	log.Printf("Fetching user info from Google OIDC endpoint...")
	resp, err := client.Get("https://openidconnect.googleapis.com/v1/userinfo")
	if err != nil {
		log.Printf("ERROR: Failed to get user info: %v", err)
		return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Failed to get user information"))
	}
	defer resp.Body.Close()
	log.Printf("User info response status: %d", resp.StatusCode)

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		log.Printf("ERROR: Non-200 status from Google: %d, body: %s", resp.StatusCode, string(body))
		return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Failed to get user information from Google"))
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Printf("ERROR: Failed to read user info body: %v", err)
		return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Failed to read user information"))
	}
	log.Printf("User info body: %s", string(body))

	var googleUser GoogleUser
	if err := json.Unmarshal(body, &googleUser); err != nil {
		log.Printf("ERROR: Failed to parse user info JSON: %v", err)
		return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Failed to parse user information"))
	}
	log.Printf("Parsed user: ID=%s, Email=%s, Name=%s", googleUser.ID, googleUser.Email, googleUser.Name)

	// Process OAuth login/registration
	log.Printf("Processing OAuth user...")
	return h.processOAuthUser(c, "google", googleUser.ID, googleUser.Email, googleUser.Name, googleUser.Picture, googleUser.VerifiedEmail)
}

// AppleLogin initiates Apple OAuth flow
// GET /api/auth/apple
func (h *OAuthHandler) AppleLogin(c *fiber.Ctx) error {
	if h.appleService == nil {
		log.Printf("ERROR: Apple OAuth not configured in handler")
		return c.Status(500).JSON(fiber.Map{
			"error": "Apple OAuth not configured",
		})
	}

	// Generate state token
	state := generateState()

	// Generate nonce for replay attack protection
	nonce := generateNonce()

	// Compute SHA-256 hash of nonce (Apple requirement)
	nonceHash := sha256.Sum256([]byte(nonce))
	nonceHashStr := base64.URLEncoding.EncodeToString(nonceHash[:])

	// Store state and original nonce in cache with 10 minute expiration
	h.cache.Set(fmt.Sprintf("oauth_state:%s", state), "apple", 10*time.Minute)
	h.cache.Set(fmt.Sprintf("oauth_nonce:%s", state), nonce, 10*time.Minute)

	// Generate OAuth URL with hashed nonce
	url := h.appleService.AuthorizationURL(state, nonceHashStr)

	log.Printf("🍎 Generated Apple OAuth URL with nonce protection")

	return c.JSON(fiber.Map{
		"url": url,
	})
}

// AppleCallback handles Apple OAuth callback
// POST /api/auth/apple/callback
func (h *OAuthHandler) AppleCallback(c *fiber.Ctx) (err error) {
	// Panic recovery for debugging
	defer func() {
		if r := recover(); r != nil {
			log.Printf("🔥 PANIC in AppleCallback: %v", r)
			// REDIRECT to frontend with error instead of returning JSON
			frontendURL := h.getFrontendURL()
			c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Internal server error"))
		}
	}()

	log.Printf("=== Apple OAuth Callback Started ===")
	log.Printf("Request Method: %s", c.Method())
	log.Printf("Content-Type: %s", c.Get("Content-Type"))

	frontendURL := h.getFrontendURL()

	if h.appleService == nil {
		log.Printf("ERROR: Apple OAuth not configured")
		return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Apple OAuth not configured"))
	}

	// Get code and state from form data (Apple uses form_post)
	code := c.FormValue("code")
	state := c.FormValue("state")
	userDataJSON := c.FormValue("user") // Only sent on first authorization

	log.Printf("Code present: %v, State present: %v", code != "", state != "")

	// Detailed logging for Apple user data
	if userDataJSON != "" {
		log.Printf("🍎 ========================================")
		log.Printf("🍎 APPLE USER DATA RECEIVED (FIRST-TIME REGISTRATION ONLY)")
		log.Printf("🍎 Raw JSON: %s", userDataJSON)
		log.Printf("🍎 ========================================")
	} else {
		log.Printf("⚠️  APPLE USER DATA NOT RECEIVED")
		log.Printf("⚠️  This is expected for repeat logins")
		log.Printf("⚠️  Apple only sends firstName/lastName on first authorization")
	}

	// Check for error
	if errorParam := c.FormValue("error"); errorParam != "" {
		errorDesc := c.FormValue("error_description", "Unknown error")
		log.Printf("ERROR: Apple returned error: %s - %s", errorParam, errorDesc)
		return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, fmt.Sprintf("Apple OAuth error: %s", errorDesc)))
	}

	if code == "" || state == "" {
		log.Printf("ERROR: Missing required parameters - code: %v, state: %v", code != "", state != "")
		return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Missing code or state parameter"))
	}

	// Verify state
	cachedProvider, found := h.cache.Get(fmt.Sprintf("oauth_state:%s", state))
	log.Printf("State verification - found: %v, provider: %s", found, cachedProvider)

	if !found || cachedProvider != "apple" {
		log.Printf("ERROR: Invalid state - expected 'apple', got '%s'", cachedProvider)
		return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Invalid state parameter"))
	}

	// Delete used state
	h.cache.Delete(fmt.Sprintf("oauth_state:%s", state))
	log.Printf("State deleted from cache")

	// Exchange code for tokens using AppleService
	log.Printf("Exchanging code for token...")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	tokenResp, err := h.appleService.ExchangeCode(ctx, code)
	if err != nil {
		log.Printf("ERROR: Failed to exchange Apple token: %v", err)
		return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Failed to exchange authorization code"))
	}
	log.Printf("Token exchange successful")

	// Parse claims from ID token using AppleService
	log.Printf("Parsing Apple ID token...")
	sub, email, nonce, emailVerified, err := h.appleService.ParseClaims(tokenResp.IDToken)
	if err != nil {
		log.Printf("ERROR: Failed to parse Apple ID token: %v", err)
		return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Failed to parse Apple ID token"))
	}

	log.Printf("Parsed Apple user: Sub=%s, Email=%s, EmailVerified=%v", sub, email, emailVerified)

	// Verify nonce to prevent replay attacks
	savedNonce, found := h.cache.Get(fmt.Sprintf("oauth_nonce:%s", state))
	if !found {
		log.Printf("ERROR: Nonce not found in cache for state: %s", state)
		return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Invalid or expired nonce"))
	}

	// Compute expected nonce hash
	nonceHash := sha256.Sum256([]byte(savedNonce))
	expectedNonce := base64.URLEncoding.EncodeToString(nonceHash[:])

	// Compare nonces
	if nonce != expectedNonce {
		log.Printf("ERROR: Nonce mismatch - expected: %s, received: %s", expectedNonce, nonce)
		return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Nonce verification failed"))
	}

	// Delete used nonce
	h.cache.Delete(fmt.Sprintf("oauth_nonce:%s", state))
	log.Printf("✅ Nonce verified successfully")

	// Handle first-time authorization user data
	var displayName string
	if userDataJSON != "" {
		var userData struct {
			Name struct {
				FirstName string `json:"firstName"`
				LastName  string `json:"lastName"`
			} `json:"name"`
		}
		if err := json.Unmarshal([]byte(userDataJSON), &userData); err == nil {
			displayName = fmt.Sprintf("%s %s", userData.Name.FirstName, userData.Name.LastName)
			log.Printf("🍎 ✅ Successfully parsed Apple user name")
			log.Printf("🍎    FirstName: '%s'", userData.Name.FirstName)
			log.Printf("🍎    LastName: '%s'", userData.Name.LastName)
			log.Printf("🍎    DisplayName: '%s'", displayName)
		} else {
			log.Printf("🍎 ❌ Failed to parse Apple user JSON: %v", err)
		}
	} else {
		log.Printf("🍎 ℹ️  No displayName for repeat login (expected)")
	}

	log.Printf("🍎 Calling processOAuthUser with:")
	log.Printf("🍎    Provider: 'apple'")
	log.Printf("🍎    Sub: '%s'", sub)
	log.Printf("🍎    Email: '%s'", email)
	log.Printf("🍎    DisplayName: '%s'", displayName)
	log.Printf("🍎    EmailVerified: %v", emailVerified)

	// Process OAuth login/registration
	log.Printf("Processing OAuth user...")
	return h.processOAuthUser(c, "apple", sub, email, displayName, "", emailVerified)
}

// processOAuthUser handles user creation or login for OAuth providers
func (h *OAuthHandler) processOAuthUser(c *fiber.Ctx, provider, providerID, email, name, avatarURL string, emailVerified bool) (err error) {
	// Panic recovery for debugging
	defer func() {
		if r := recover(); r != nil {
			log.Printf("🔥🔥🔥 PANIC in processOAuthUser: %v", r)
			log.Printf("🔥 Stack trace will be printed by Go runtime")
			err = c.Status(500).JSON(fiber.Map{"error": "internal server error"})
		}
	}()

	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	log.Printf("🚀 [PROCESS-OAUTH-USER] НАЧАЛО ОБРАБОТКИ")
	log.Printf("🚀 [PROCESS-OAUTH-USER] Provider: '%s'", provider)
	log.Printf("🚀 [PROCESS-OAUTH-USER] ProviderID: '%s'", providerID)
	log.Printf("🚀 [PROCESS-OAUTH-USER] Email: '%s'", email)
	log.Printf("🚀 [PROCESS-OAUTH-USER] Name: '%s'", name)
	log.Printf("🚀 [PROCESS-OAUTH-USER] AvatarURL: '%s'", avatarURL)
	log.Printf("🚀 [PROCESS-OAUTH-USER] EmailVerified: %v", emailVerified)
	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	// Validate required fields
	log.Printf("📋 [STEP-1] Валидация входных данных...")
	if providerID == "" {
		log.Printf("❌ [STEP-1] ОШИБКА: Empty provider ID")
		frontendURL := h.getFrontendURL()
		return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Invalid OAuth response: missing user ID"))
	}
	log.Printf("✅ [STEP-1] Валидация пройдена: ProviderID присутствует")

	var (
		user      models.User
		tokenPair *auth.TokenPairWithJTI
		session   *models.Session
	)

	// Try to find user by OAuth provider
	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	log.Printf("🔍 [STEP-2] Поиск пользователя в БД...")
	log.Printf("🔍 [STEP-2] Query: oauth_provider = '%s' AND oauth_provider_id = '%s'", provider, providerID)
	err = h.db.DB.Where("oauth_provider = ? AND oauth_provider_id = ?", provider, providerID).First(&user).Error
	if err == nil {
		log.Printf("✅ [STEP-2] Пользователь НАЙДЕН в БД")
		log.Printf("✅ [STEP-2] User ID: %s", user.ID)
		log.Printf("✅ [STEP-2] Username: %s", user.Username)
		log.Printf("✅ [STEP-2] Email: %s", user.Email)
	} else if err == gorm.ErrRecordNotFound {
		log.Printf("ℹ️  [STEP-2] Пользователь НЕ НАЙДЕН (новая регистрация)")
	} else {
		log.Printf("❌ [STEP-2] ОШИБКА БД: %v", err)
	}
	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	if err == gorm.ErrRecordNotFound {
		log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		log.Printf("👤 [STEP-3] Обработка НОВОГО пользователя...")
		// Check if email already exists
		if email != "" {
			log.Printf("📧 [STEP-3A] Проверка существования email: '%s'", email)
			existingUser := models.User{}
			if err := h.db.DB.Where("email = ?", email).First(&existingUser).Error; err == nil {
				log.Printf("⚠️  [STEP-3A] Email УЖЕ СУЩЕСТВУЕТ! Выполняем AUTO-LINK...")
				log.Printf("⚠️  [STEP-3A] Existing User ID: %s", existingUser.ID)
				log.Printf("⚠️  [STEP-3A] Existing Username: %s", existingUser.Username)

				// AUTO-LINK: Update existing user with OAuth info
				log.Printf("🔗 [STEP-3A] Обновляем существующего пользователя...")
				existingUser.OAuthProvider = provider
				existingUser.OAuthProviderID = providerID
				if existingUser.AvatarURL == "" && avatarURL != "" {
					log.Printf("🔗 [STEP-3A] Обновляем Avatar URL")
					existingUser.AvatarURL = avatarURL
				}
				if existingUser.DisplayName == "" && name != "" {
					log.Printf("🔗 [STEP-3A] Обновляем Display Name: '%s'", name)
					existingUser.DisplayName = name
				}

				log.Printf("🔗 [STEP-3A] Сохраняем изменения в БД...")
				if err := h.db.DB.Save(&existingUser).Error; err != nil {
					log.Printf("❌ [STEP-3A] КРИТИЧЕСКАЯ ОШИБКА при сохранении: %v", err)
					log.Printf("❌ [STEP-3A] User ID: %s", existingUser.ID)
					frontendURL := h.getFrontendURL()
					return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Failed to link OAuth account"))
				}

				log.Printf("✅✅✅ [STEP-3A] OAuth account успешно AUTO-LINKED!")
				log.Printf("✅ [STEP-3A] User ID: %s", existingUser.ID)
				user = existingUser
			} else {
				log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
				log.Printf("🆕 [STEP-3B] Создание НОВОГО пользователя...")

				// Validate email
				if email == "" {
					log.Printf("❌ [STEP-3B] ОШИБКА: Email не предоставлен OAuth провайдером")
					frontendURL := h.getFrontendURL()
					return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Email not provided by OAuth provider. Please grant email permissions."))
				}
				log.Printf("✅ [STEP-3B] Email валиден: '%s'", email)

				// Create new user
				log.Printf("🆕 [STEP-3B] Генерация username из email...")
				username := generateUsernameFromEmail(email)
				log.Printf("🆕 [STEP-3B] Сгенерированный username: '%s'", username)

				// Ensure username is unique
				log.Printf("🆕 [STEP-3B] Проверка уникальности username...")
				username = ensureUniqueUsername(h.db.DB, username)
				log.Printf("🆕 [STEP-3B] Финальный уникальный username: '%s'", username)

				// Set default images (use OAuth avatar if provided, otherwise use default)
				defaultAvatar := "https://d1xltpuqw8istm.cloudfront.net/defaults/default-avatar.png"
				defaultBanner := "https://d1xltpuqw8istm.cloudfront.net/defaults/default-banner.jpg"

				finalAvatarURL := defaultAvatar
				if avatarURL != "" {
					finalAvatarURL = avatarURL // Use Google avatar if provided
				}

				user = models.User{
					Username:        username,
					Email:           email,
					DisplayName:     name,
					AvatarURL:       finalAvatarURL,
					HeaderURL:       defaultBanner,
					OAuthProvider:   provider,
					OAuthProviderID: providerID,
					IsEmailVerified: emailVerified,
					Password:        "", // No password for OAuth users initially
				}

				log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
				log.Printf("💾 [STEP-3B] Подготовка данных пользователя для БД:")
				log.Printf("💾    Username: '%s'", username)
				log.Printf("💾    Email: '%s'", email)
				log.Printf("💾    DisplayName: '%s'", name)
				log.Printf("💾    AvatarURL: '%s'", finalAvatarURL)
				log.Printf("💾    OAuthProvider: '%s'", provider)
				log.Printf("💾    OAuthProviderID: '%s'", providerID)
				log.Printf("💾    IsEmailVerified: %v", emailVerified)
				log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

				log.Printf("💾 [STEP-3B] Вызов h.db.DB.Create(&user)...")
				if err := h.db.DB.Create(&user).Error; err != nil {
					log.Printf("❌❌❌ [STEP-3B] КРИТИЧЕСКАЯ ОШИБКА при создании пользователя!")
					log.Printf("❌ [STEP-3B] Error: %v", err)
					log.Printf("❌ [STEP-3B] Error Type: %T", err)
					log.Printf("❌ [STEP-3B] Username: '%s'", username)
					log.Printf("❌ [STEP-3B] Email: '%s'", email)
					frontendURL := h.getFrontendURL()
					return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Failed to create user"))
				}
				log.Printf("✅✅✅ [STEP-3B] Пользователь УСПЕШНО создан в БД!")
				log.Printf("✅ [STEP-3B] User ID: %s", user.ID)
				log.Printf("✅ [STEP-3B] Username: %s", user.Username)
				log.Printf("✅ [STEP-3B] DisplayName: '%s'", user.DisplayName)
				log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

				// Telegram notification - новый пользователь через OAuth
				log.Printf("📱 [TELEGRAM] ========== OAUTH NOTIFICATION CHECK ==========")
				log.Printf("📱 [TELEGRAM] Provider: %s", provider)
				log.Printf("📱 [TELEGRAM] Username: %s", user.Username)
				log.Printf("📱 [TELEGRAM] Email: %s", user.Email)
				log.Printf("📱 [TELEGRAM] TelegramNotifier is nil: %v", h.telegramNotifier == nil)

				if h.telegramNotifier != nil {
					log.Printf("📱 [TELEGRAM] ✅ TelegramNotifier available, sending notification...")

					// Send notification in goroutine with error recovery
					go func() {
						defer func() {
							if r := recover(); r != nil {
								log.Printf("📱 [TELEGRAM] ❌ PANIC in notification goroutine: %v", r)
							}
						}()

						log.Printf("📱 [TELEGRAM] Calling NotifyUserRegistered(%s, %s)...", user.Username, user.Email)
						h.telegramNotifier.NotifyUserRegistered(user.Username, user.Email)
						log.Printf("📱 [TELEGRAM] ✅ OAuth registration notification sent!")
						log.Printf("📱 [TELEGRAM] User: %s (%s)", user.Username, provider)
					}()

					log.Printf("📱 [TELEGRAM] Notification goroutine started")
				} else {
					log.Printf("📱 [TELEGRAM] ⚠️ TelegramNotifier is nil - notification NOT sent!")
					log.Printf("📱 [TELEGRAM] This usually means TELEGRAM_BOT_TOKEN or TELEGRAM_CHAT_ID not configured")
				}

				log.Printf("📱 [TELEGRAM] ========== END OAUTH NOTIFICATION CHECK ==========")

				// Generate referral code
				log.Printf("🎫 [STEP-3B] Генерация реферального кода...")
				referralCode := models.ReferralCode{
					ID:        uuid.New(),
					UserID:    user.ID,
					Code:      utils.GenerateReferralCode(),
					TotalUses: 0,
					IsActive:  true,
				}
				log.Printf("🎫 [STEP-3B] Реферальный код: '%s'", referralCode.Code)
				if err := h.db.DB.Create(&referralCode).Error; err != nil {
					log.Printf("⚠️  [STEP-3B] WARNING: Не удалось создать реферальный код: %v", err)
				} else {
					log.Printf("✅ [STEP-3B] Реферальный код создан успешно")
				}
				log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
			}
		} else {
			log.Printf("❌ [STEP-3] ОШИБКА: Email не предоставлен OAuth провайдером")
			frontendURL := h.getFrontendURL()
			return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Email not provided by OAuth provider"))
		}
		log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	} else if err != nil {
		log.Printf("❌ [STEP-2] КРИТИЧЕСКАЯ ОШИБКА БД: %v", err)
		frontendURL := h.getFrontendURL()
		return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Database error"))
	} else {
		log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		log.Printf("👤 [STEP-2B] Пользователь уже существует - ВХОД")
		log.Printf("👤 [STEP-2B] User ID: %s", user.ID)
		log.Printf("👤 [STEP-2B] Username: %s", user.Username)
		log.Printf("👤 [STEP-2B] Email: %s", user.Email)
		log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	}

	// Check if 2FA is enabled
	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	log.Printf("🔐 [STEP-4] Проверка 2FA...")
	if user.Is2FAEnabled {
		log.Printf("⚠️  [STEP-4] 2FA ВКЛЮЧЕН - требуется верификация")
		log.Printf("⚠️  [STEP-4] Редирект на 2FA страницу")
		frontendURL := h.getFrontendURL()
		return c.Redirect(fmt.Sprintf("%s/auth/callback?requires_2fa=true&email=%s", frontendURL, user.Email))
	}
	log.Printf("✅ [STEP-4] 2FA не включен, продолжаем...")
	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	// Generate tokens using NEW jwtutil system
	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	log.Printf("🔐 [STEP-5] ГЕНЕРАЦИЯ JWT ТОКЕНОВ")
	log.Printf("🔐 [STEP-5] User ID: %s", user.ID)
	log.Printf("🔐 [STEP-5] User Email: %s", user.Email)
	log.Printf("🔐 [STEP-5] User Role: %s", user.Role)

	if h.jwtConfig != nil {
		// NEW SYSTEM: jwtutil (RS256)
		log.Printf("✅ [STEP-5] Используется НОВАЯ система jwtutil (RS256)")
		log.Printf("✅ [STEP-5] Mode: %s", h.jwtConfig.Mode)
		log.Printf("🔐 [STEP-5] Вызов jwtutil.GenerateTokenPair()...")
		jwtTokens, err := jwtutil.GenerateTokenPair(h.jwtConfig, user.ID.String(), user.Email, user.Role, 1)
		if err != nil {
			log.Printf("❌❌❌ [STEP-5] КРИТИЧЕСКАЯ ОШИБКА генерации токенов!")
			log.Printf("❌ [STEP-5] Error: %v", err)
			log.Printf("❌ [STEP-5] Error Type: %T", err)
			log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
			frontendURL := h.getFrontendURL()
			return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Failed to generate tokens"))
		}

		log.Printf("✅✅✅ [STEP-5] Токены УСПЕШНО сгенерированы!")
		log.Printf("✅ [STEP-5] Access Token length: %d", len(jwtTokens.AccessToken))
		log.Printf("✅ [STEP-5] Refresh Token length: %d", len(jwtTokens.RefreshToken))
		log.Printf("✅ [STEP-5] Access UUID: %s", jwtTokens.AccessUUID)
		log.Printf("✅ [STEP-5] Refresh UUID: %s", jwtTokens.RefreshUUID)
		log.Printf("✅ [STEP-5] Access JTI: %s", jwtTokens.AccessJTI)
		log.Printf("✅ [STEP-5] Refresh JTI: %s", jwtTokens.RefreshJTI)
		log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

		// Convert jwtutil tokens to auth.TokenPairWithJTI format for compatibility
		log.Printf("🔄 [STEP-5] Конвертация токенов для совместимости...")
		log.Printf("🔄 [STEP-5] Parsing Refresh JTI: %s", jwtTokens.RefreshJTI)
		refreshJTI, err := uuid.Parse(jwtTokens.RefreshJTI)
		if err != nil {
			log.Printf("❌ [STEP-5] ОШИБКА парсинга Refresh JTI: %v", err)
			frontendURL := h.getFrontendURL()
			return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Failed to process tokens"))
		}
		log.Printf("✅ [STEP-5] Refresh JTI успешно распарсен")

		tokenPair = &auth.TokenPairWithJTI{
			TokenPair: &auth.TokenPair{
				AccessToken:  jwtTokens.AccessToken,
				RefreshToken: jwtTokens.RefreshToken,
				ExpiresIn:    jwtTokens.ExpiresIn,
			},
			RefreshJTI: refreshJTI,
		}

		// Save UUIDs to Redis for revocation check
		log.Printf("💾 [STEP-5] Сохранение UUID токенов в Redis...")
		ctx := context.Background()
		accessTTL := jwtTokens.AccessExpires.Sub(time.Now())
		refreshTTL := jwtTokens.RefreshExpires.Sub(time.Now())
		log.Printf("💾 [STEP-5] Access TTL: %v", accessTTL)
		log.Printf("💾 [STEP-5] Refresh TTL: %v", refreshTTL)

		log.Printf("💾 [STEP-5] Сохранение Access UUID в Redis...")
		if err := h.cache.Client.Set(ctx, jwtTokens.AccessUUID, user.ID.String(), accessTTL).Err(); err != nil {
			log.Printf("⚠️  [STEP-5] WARNING: Не удалось сохранить Access UUID в Redis: %v", err)
		} else {
			log.Printf("✅ [STEP-5] Access UUID сохранен в Redis")
		}

		log.Printf("💾 [STEP-5] Сохранение Refresh UUID в Redis...")
		if err := h.cache.Client.Set(ctx, jwtTokens.RefreshUUID, user.ID.String(), refreshTTL).Err(); err != nil {
			log.Printf("⚠️  [STEP-5] WARNING: Не удалось сохранить Refresh UUID в Redis: %v", err)
		} else {
			log.Printf("✅ [STEP-5] Refresh UUID сохранен в Redis")
		}
		log.Printf("✅ [STEP-5] Token UUIDs сохранены в Redis")
		log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	} else {
		// OLD SYSTEM: Fallback to HS256
		log.Printf("⚠️  [STEP-5] Используется СТАРАЯ система HS256 (fallback)")
		tokenPair, err = auth.GenerateTokenPair(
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
		if err != nil {
			log.Printf("❌ [OAUTH-TOKEN-GEN] Token generation failed: %v", err)
			frontendURL := h.getFrontendURL()
			return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Failed to generate tokens"))
		}
		log.Printf("✅ [STEP-5] Токены старой системы сгенерированы")
		log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	}

	// Create session
	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	log.Printf("📝 [STEP-6] Создание сессии пользователя...")
	sessionService := services.NewSessionService(h.db.DB, h.cache)

	// Use SHA-256 hash of refresh token before bcrypt to avoid 72-byte limit
	tokenHash := sha256.Sum256([]byte(tokenPair.TokenPair.RefreshToken))
	tokenHashStr := base64.StdEncoding.EncodeToString(tokenHash[:])

	refreshTokenHash, hashErr := utils.HashPassword(tokenHashStr)
	if hashErr != nil {
		log.Printf("ERROR: Failed to hash refresh token: %v", hashErr)
		frontendURL := h.getFrontendURL()
		return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Failed to process tokens"))
	}
	expiresAt := time.Now().Add(time.Duration(h.config.JWT.RefreshExpiry) * 24 * time.Hour)

	session, err = sessionService.CreateSession(user.ID, c, refreshTokenHash, tokenPair.RefreshJTI, expiresAt)
	if err != nil {
		log.Printf("❌ [STEP-6] ОШИБКА создания сессии: %v", err)
		frontendURL := h.getFrontendURL()
		return c.Redirect(fmt.Sprintf("%s/auth/callback?error=%s", frontendURL, "Failed to create session"))
	}
	log.Printf("✅ [STEP-6] Сессия создана: ID=%s", session.ID)
	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	// Update last active
	log.Printf("⏰ [STEP-7] Обновление last_active_at...")
	now := time.Now()
	user.LastActiveAt = &now
	if err := h.db.DB.Save(&user).Error; err != nil {
		log.Printf("⚠️  [STEP-7] WARNING: Не удалось обновить last_active: %v", err)
	} else {
		log.Printf("✅ [STEP-7] last_active_at обновлен")
	}

	// Determine frontend URL and cookie settings based on environment
	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	log.Printf("🍪 [STEP-8] Настройка cookies и редиректа...")
	var frontendURL string
	var cookieDomain string
	var cookieSecure bool
	var cookieSameSite string

	if h.config.Server.Env == "production" {
		frontendURL = "https://social.tyriantrade.com"
		cookieDomain = ".tyriantrade.com"
		cookieSecure = true
		cookieSameSite = "None"
	} else {
		frontendURL = "http://localhost:5173"
		cookieDomain = "" // Empty for localhost
		cookieSecure = false
		cookieSameSite = "Lax"
	}

	// Set refresh token cookie
	log.Printf("🍪 [STEP-8] Установка refresh_token cookie...")
	log.Printf("🍪    Domain: %s", cookieDomain)
	log.Printf("🍪    Secure: %v", cookieSecure)
	log.Printf("🍪    SameSite: %s", cookieSameSite)
	c.Cookie(&fiber.Cookie{
		Name:     "refresh_token",
		Value:    tokenPair.TokenPair.RefreshToken,
		HTTPOnly: true,
		Secure:   cookieSecure,
		SameSite: cookieSameSite,
		Domain:   cookieDomain,
		MaxAge:   86400 * h.config.JWT.RefreshExpiry,
		Path:     "/",
	})
	log.Printf("✅ [STEP-8] refresh_token cookie установлена")

	// FIX: RS256 tokens are too large for cookies (~600 chars each = ~1200 total)
	// This causes "431 Request Header Fields Too Large" error
	// SOLUTION: Pass access token via URL parameter (will be stored in sessionStorage and cleared immediately)
	// Refresh token stays in httpOnly cookie (secure)
	redirectURL := fmt.Sprintf("%s/auth/callback?success=true&token=%s", frontendURL, tokenPair.TokenPair.AccessToken)

	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	log.Printf("✅✅✅ [FINAL] OAuth вход УСПЕШЕН для пользователя: %s", user.ID)
	log.Printf("✅ [FINAL] Username: %s", user.Username)
	log.Printf("✅ [FINAL] Email: %s", user.Email)
	log.Printf("✅ [FINAL] Provider: %s", provider)
	log.Printf("✅ [FINAL] Редирект на: %s", frontendURL)
	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	// APPLE FIX: Apple uses POST callback (form_post mode)
	// HTTP redirect after POST doesn't preserve URL parameters properly
	// Use HTML+JS redirect instead to force client-side GET request
	if provider == "apple" {
		log.Printf("🍎 [APPLE-FIX] Using HTML redirect for Apple OAuth")
		htmlRedirect := fmt.Sprintf(`
<!DOCTYPE html>
<html>
<head>
    <title>Redirecting...</title>
    <meta charset="utf-8">
</head>
<body>
    <div style="display: flex; align-items: center; justify-content: center; min-height: 100vh; background: #0C1014; color: white; font-family: system-ui, -apple-system, sans-serif;">
        <div style="text-align: center;">
            <div style="margin-bottom: 20px;">
                <svg style="animation: spin 1s linear infinite;" width="40" height="40" viewBox="0 0 24 24" fill="none">
                    <circle cx="12" cy="12" r="10" stroke="#A06AFF" stroke-width="4" stroke-dasharray="31.4 31.4" stroke-linecap="round"/>
                </svg>
            </div>
            <p style="font-size: 16px; margin: 0;">Completing authentication...</p>
        </div>
    </div>
    <style>
        @keyframes spin {
            from { transform: rotate(0deg); }
            to { transform: rotate(360deg); }
        }
    </style>
    <script>
        // Immediate redirect with token in URL (will be saved to sessionStorage and cleared)
        window.location.href = '%s';
    </script>
</body>
</html>`, redirectURL)
		
		return c.Type("html").SendString(htmlRedirect)
	}

	// Google and other providers: use standard HTTP redirect
	return c.Redirect(redirectURL)
}

// generateUsernameFromEmail creates a username from email
func generateUsernameFromEmail(email string) string {
	// Extract username part before @
	atIndex := 0
	for i, char := range email {
		if char == '@' {
			atIndex = i
			break
		}
	}

	if atIndex == 0 {
		return fmt.Sprintf("user_%d", time.Now().Unix())
	}

	username := email[:atIndex]
	// Remove special characters
	cleaned := ""
	for _, char := range username {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') || char == '_' {
			cleaned += string(char)
		}
	}

	if len(cleaned) < 3 {
		return fmt.Sprintf("user_%d", time.Now().Unix())
	}

	return cleaned
}

// ensureUniqueUsername checks if username exists and appends number if needed
func ensureUniqueUsername(db *gorm.DB, username string) string {
	originalUsername := username
	counter := 1

	for {
		var existingUser models.User
		if err := db.Where("username = ?", username).First(&existingUser).Error; err == gorm.ErrRecordNotFound {
			return username
		}
		username = fmt.Sprintf("%s%d", originalUsername, counter)
		counter++
	}
}

// SetPasswordForOAuthUser allows OAuth users to set a password
// POST /api/auth/oauth/set-password
func (h *OAuthHandler) SetPasswordForOAuthUser(c *fiber.Ctx) error {
	type SetPasswordRequest struct {
		Password string `json:"password" validate:"required,min=8"`
	}

	var req SetPasswordRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(400).JSON(fiber.Map{
			"error": "Invalid request body",
		})
	}

	// Get user from context (requires auth)
	userID := c.Locals("userID")
	if userID == nil {
		return c.Status(401).JSON(fiber.Map{
			"error": "Unauthorized",
		})
	}

	// Validate password strength
	if valid, msg := utils.ValidatePassword(req.Password); !valid {
		return c.Status(400).JSON(fiber.Map{
			"error": msg,
		})
	}

	// Get user
	var user models.User
	if err := h.db.DB.First(&user, "id = ?", userID).Error; err != nil {
		return c.Status(404).JSON(fiber.Map{
			"error": "User not found",
		})
	}

	// Check if user already has a password
	if user.Password != "" {
		return c.Status(400).JSON(fiber.Map{
			"error": "Password already set. Use change password endpoint instead.",
		})
	}

	// Hash password
	hashedPassword, err := utils.HashPassword(req.Password)
	if err != nil {
		return c.Status(500).JSON(fiber.Map{
			"error": "Failed to process password",
		})
	}

	// Update password
	h.db.DB.Model(&user).Update("password", hashedPassword)

	return c.JSON(fiber.Map{
		"message": "Password set successfully. You can now login with email and password.",
	})
}

// UnlinkOAuthProvider removes OAuth provider from account
// POST /api/auth/oauth/unlink
func (h *OAuthHandler) UnlinkOAuthProvider(c *fiber.Ctx) error {
	type UnlinkRequest struct {
		Password string `json:"password" validate:"required"`
	}

	var req UnlinkRequest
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

	// Check if OAuth is linked
	if user.OAuthProvider == "" {
		return c.Status(400).JSON(fiber.Map{
			"error": "No OAuth provider linked to this account",
		})
	}

	// Verify user has a password (can't unlink if no alternative login method)
	if user.Password == "" {
		return c.Status(400).JSON(fiber.Map{
			"error": "Cannot unlink OAuth provider. Please set a password first.",
		})
	}

	// Verify password
	if !utils.CheckPassword(req.Password, user.Password) {
		return c.Status(401).JSON(fiber.Map{
			"error": "Invalid password",
		})
	}

	// Unlink OAuth provider
	h.db.DB.Model(&user).Updates(map[string]interface{}{
		"oauth_provider":    "",
		"oauth_provider_id": "",
	})

	return c.JSON(fiber.Map{
		"message": "OAuth provider unlinked successfully",
	})
}

// GetOAuthStatus returns current OAuth linking status
// GET /api/auth/oauth/status
func (h *OAuthHandler) GetOAuthStatus(c *fiber.Ctx) error {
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

	hasPassword := user.Password != ""
	hasOAuth := user.OAuthProvider != ""

	return c.JSON(fiber.Map{
		"has_password":     hasPassword,
		"has_oauth":        hasOAuth,
		"oauth_provider":   user.OAuthProvider,
		"can_unlink_oauth": hasPassword && hasOAuth,
		"can_set_password": hasOAuth && !hasPassword,
	})
}
