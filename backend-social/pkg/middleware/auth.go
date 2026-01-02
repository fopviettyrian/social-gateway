package middleware

import (
	"log"
	"strings"

	"custom-backend/configs"
	"custom-backend/internal/auth"
	"custom-backend/internal/jwtutil"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// JWTMiddleware validates JWT token and injects user info into context
func JWTMiddleware(config *configs.Config) fiber.Handler {
	// Initialize jwtutil config for RS256 validation
	jwtCfg, err := jwtutil.LoadFromEnv()
	if err != nil {
		log.Printf("⚠️  Warning: Failed to load jwtutil config, falling back to HS256: %v", err)
		jwtCfg = nil
	}

	return func(c *fiber.Ctx) error {
		requestPath := c.Path()
		requestMethod := c.Method()
		log.Printf("🔐 [JWTMiddleware] %s %s - Starting validation", requestMethod, requestPath)
		
		var token string

		// Try to get token from Authorization header first
		authHeader := c.Get("Authorization")
		if authHeader != "" {
			log.Printf("🔐 [JWTMiddleware] Token source: Authorization header")
			// Check Bearer scheme
			parts := strings.Split(authHeader, " ")
			if len(parts) != 2 || parts[0] != "Bearer" {
				log.Printf("❌ [JWTMiddleware] Invalid authorization format")
				c.Set("WWW-Authenticate", `Bearer realm="api", error="invalid_request"`)
				return c.Status(401).JSON(fiber.Map{
					"error": "Invalid authorization format. Use: Bearer <token>",
				})
			}
			token = parts[1]
		} else {
			// If no Authorization header, try to get token from cookie
			token = c.Cookies("access_token")
			if token == "" {
				log.Printf("❌ [JWTMiddleware] No token found in header or cookie")
				c.Set("WWW-Authenticate", `Bearer realm="api", error="missing_token"`)
				return c.Status(401).JSON(fiber.Map{
					"error": "Missing authorization token",
				})
			}
			log.Printf("🔐 [JWTMiddleware] Token source: Cookie")
		}

		log.Printf("🔐 [JWTMiddleware] Token preview: %s...", token[:min(20, len(token))])

		// Try RS256 validation first (for OAuth tokens)
		if jwtCfg != nil {
			log.Printf("🔐 [JWTMiddleware] Trying RS256 validation...")
			customClaims, err := jwtutil.ParseAndValidate(jwtCfg, token)
			if err == nil {
				log.Printf("🔐 [JWTMiddleware] RS256 validation successful")
				log.Printf("   📋 Claims - user_id: '%s', sub: '%s', email: '%s'", customClaims.UserID, customClaims.Subject, customClaims.Email)
				
				// Try to parse user_id claim first
				var userID uuid.UUID
				var userIDSource string
				
				if customClaims.UserID != "" {
					log.Printf("🔄 [JWTMiddleware] Attempting to parse 'user_id' claim: '%s'", customClaims.UserID)
					parsedID, parseErr := uuid.Parse(customClaims.UserID)
					if parseErr == nil {
						userID = parsedID
						userIDSource = "user_id"
						log.Printf("✅ [JWTMiddleware] Successfully parsed 'user_id' claim: %s", userID)
					} else {
						log.Printf("⚠️  [JWTMiddleware] Failed to parse 'user_id' claim: %v", parseErr)
					}
				}
				
				// Fallback to 'sub' claim if user_id failed or is empty
				if userID == uuid.Nil && customClaims.Subject != "" {
					log.Printf("🔄 [JWTMiddleware] Falling back to 'sub' claim: '%s'", customClaims.Subject)
					parsedID, parseErr := uuid.Parse(customClaims.Subject)
					if parseErr == nil {
						userID = parsedID
						userIDSource = "sub"
						log.Printf("✅ [JWTMiddleware] Successfully parsed 'sub' claim: %s", userID)
					} else {
						log.Printf("❌ [JWTMiddleware] Failed to parse 'sub' claim: %v", parseErr)
					}
				}
				
				// If both failed, return error
				if userID == uuid.Nil {
					log.Printf("❌ [JWTMiddleware] CRITICAL: Both 'user_id' and 'sub' claims are missing or invalid")
					log.Printf("❌ [JWTMiddleware] Token claims - Email: %s, Role: %s, Issuer: %s", customClaims.Email, customClaims.Role, customClaims.Issuer)
					c.Set("WWW-Authenticate", `Bearer realm="api", error="invalid_token"`)
					return c.Status(401).JSON(fiber.Map{
						"error": "Invalid user ID in token",
					})
				}
				
				// Parse session ID (JTI)
				sessionID, err := uuid.Parse(customClaims.ID)
				if err != nil {
					log.Printf("⚠️  [JWTMiddleware] Invalid session_id (jti) in RS256 token: %s (error: %v)", customClaims.ID, err)
					// Session ID is less critical, use Nil UUID
					sessionID = uuid.Nil
				}

				log.Printf("✅ [JWTMiddleware] RS256 token validated - userID: %s (from '%s'), email: %s, path: %s", userID, userIDSource, customClaims.Email, requestPath)
				
				// Set individual fields in context
				c.Locals("userID", userID)
				c.Locals("username", customClaims.Email) // Use email as username for OAuth
				c.Locals("email", customClaims.Email)
				c.Locals("sessionID", sessionID)
				
				// IMPORTANT: Also set claims object for handlers that expect it (e.g., ticket handler)
				jwtClaims := &auth.JWTClaims{
					UserID:   userID,
					Email:    customClaims.Email,
					Username: customClaims.Email,
					Role:     customClaims.Role,
				}
				c.Locals("claims", jwtClaims)

				return c.Next()
			} else {
				log.Printf("⚠️  [JWTMiddleware] RS256 validation failed: %v, trying HS256 fallback...", err)
			}
		}

		// Fallback to HS256 validation (for regular login tokens)
		log.Printf("🔐 [JWTMiddleware] Trying HS256 validation...")
		claims, err := auth.ValidateAccessToken(token, config.JWT.AccessSecret)
		if err != nil {
			log.Printf("❌ [JWTMiddleware] HS256 validation failed: %v", err)
			c.Set("WWW-Authenticate", `Bearer realm="api", error="invalid_token"`)
			return c.Status(401).JSON(fiber.Map{
				"error": "Invalid or expired token",
			})
		}

		// Inject user info into context
		log.Printf("✅ [JWTMiddleware] HS256 token validated - userID: %s, username: %s, path: %s", claims.UserID, claims.Username, requestPath)
		c.Locals("userID", claims.UserID)
		c.Locals("username", claims.Username)
		c.Locals("email", claims.Email)
		c.Locals("sessionID", claims.ID) // Add session ID from JWT ID (JTI)
		
		// IMPORTANT: Also set claims object for handlers that expect it (e.g., ticket handler)
		c.Locals("claims", claims)

		return c.Next()
	}
}

// Helper function for min
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// OptionalJWTMiddleware validates token if present, but doesn't require it
func OptionalJWTMiddleware(config *configs.Config) fiber.Handler {
	// Initialize jwtutil config for RS256 validation
	jwtCfg, err := jwtutil.LoadFromEnv()
	if err != nil {
		log.Printf("⚠️  Warning: Failed to load jwtutil config for OptionalJWT: %v", err)
		jwtCfg = nil
	}

	return func(c *fiber.Ctx) error {
		var token string

		// Try Authorization header first
		authHeader := c.Get("Authorization")
		if authHeader != "" {
			parts := strings.Split(authHeader, " ")
			if len(parts) != 2 || parts[0] != "Bearer" {
				return c.Next()
			}
			token = parts[1]
		} else {
			// Try cookie
			token = c.Cookies("access_token")
			if token == "" {
				return c.Next()
			}
		}

		// Try RS256 validation first (for OAuth tokens)
		if jwtCfg != nil {
			customClaims, err := jwtutil.ParseAndValidate(jwtCfg, token)
			if err == nil {
				// RS256 token validated successfully
				log.Printf("🔐 [OptionalJWTMiddleware] RS256 validation successful")
				log.Printf("   📋 Claims - user_id: '%s', sub: '%s', email: '%s'", customClaims.UserID, customClaims.Subject, customClaims.Email)
				
				// Try to parse user_id claim first
				var userID uuid.UUID
				var userIDSource string
				
				if customClaims.UserID != "" {
					log.Printf("🔄 [OptionalJWTMiddleware] Attempting to parse 'user_id' claim: '%s'", customClaims.UserID)
					parsedID, parseErr := uuid.Parse(customClaims.UserID)
					if parseErr == nil {
						userID = parsedID
						userIDSource = "user_id"
						log.Printf("✅ [OptionalJWTMiddleware] Successfully parsed 'user_id' claim: %s", userID)
					} else {
						log.Printf("⚠️  [OptionalJWTMiddleware] Failed to parse 'user_id' claim: %v", parseErr)
					}
				}
				
				// Fallback to 'sub' claim if user_id failed or is empty
				if userID == uuid.Nil && customClaims.Subject != "" {
					log.Printf("🔄 [OptionalJWTMiddleware] Falling back to 'sub' claim: '%s'", customClaims.Subject)
					parsedID, parseErr := uuid.Parse(customClaims.Subject)
					if parseErr == nil {
						userID = parsedID
						userIDSource = "sub"
						log.Printf("✅ [OptionalJWTMiddleware] Successfully parsed 'sub' claim: %s", userID)
					} else {
						log.Printf("❌ [OptionalJWTMiddleware] Failed to parse 'sub' claim: %v", parseErr)
					}
				}
				
				// For optional middleware: if both failed, just continue without userID
				if userID == uuid.Nil {
					log.Printf("⚠️  [OptionalJWTMiddleware] Both 'user_id' and 'sub' claims are missing or invalid, continuing without authentication")
					return c.Next()
				}
				
				// Parse session ID (JTI)
				sessionID, err := uuid.Parse(customClaims.ID) // JTI is in RegisteredClaims.ID
				if err != nil {
					log.Printf("⚠️  [OptionalJWTMiddleware] Invalid session_id (jti) in RS256 token: %s (error: %v)", customClaims.ID, err)
					// Session ID is less critical, use Nil UUID
					sessionID = uuid.Nil
				}

				log.Printf("✅ [OptionalJWTMiddleware] RS256 token validated - userID: %s (from '%s'), email: %s", userID, userIDSource, customClaims.Email)
				c.Locals("userID", userID)
				c.Locals("username", customClaims.Email) // Use email as username for OAuth
				c.Locals("email", customClaims.Email)
				c.Locals("sessionID", sessionID)

				return c.Next()
			}
		}

		// Fallback to HS256 validation (for regular login tokens)
		claims, err := auth.ValidateAccessToken(token, config.JWT.AccessSecret)
		if err != nil {
			return c.Next()
		}

		c.Locals("userID", claims.UserID)
		c.Locals("username", claims.Username)
		c.Locals("email", claims.Email)
		c.Locals("sessionID", claims.ID) // Add session ID from JWT ID (JTI)

		return c.Next()
	}
}

// GetUserID extracts user ID from context
func GetUserID(c *fiber.Ctx) (uuid.UUID, error) {
	requestPath := c.Path()
	log.Printf("🔍 [GetUserID] Called from path: %s", requestPath)
	
	// Log Authorization header (first 20 chars only - no token leak)
	authHeader := c.Get("Authorization")
	if authHeader != "" {
		preview := authHeader
		if len(authHeader) > 27 { // "Bearer " + 20 chars
			preview = authHeader[:27] + "..."
		}
		log.Printf("🔍 [GetUserID] Auth header present: %s", preview)
	} else {
		log.Printf("⚠️  [GetUserID] No Authorization header found")
	}
	
	userID := c.Locals("userID")
	if userID == nil {
		log.Printf("❌ [GetUserID] userID NOT FOUND in context (path: %s)", requestPath)
		log.Printf("❌ [GetUserID] This means JWTMiddleware did not set userID - token validation failed")
		return uuid.Nil, fiber.NewError(401, "Unauthorized")
	}

	log.Printf("🔍 [GetUserID] userID from context - type: %T, value: %v", userID, userID)
	
	// Try direct UUID type assertion first (most common case)
	id, ok := userID.(uuid.UUID)
	if ok {
		log.Printf("✅ [GetUserID] Successfully extracted userID: %s (path: %s)", id, requestPath)
		return id, nil
	}
	
	// Fallback: Try parsing from string (in case middleware stored as string)
	log.Printf("⚠️  [GetUserID] userID is not uuid.UUID type, attempting string parse...")
	if strID, isString := userID.(string); isString {
		log.Printf("🔄 [GetUserID] Attempting uuid.Parse from string: '%s'", strID)
		parsedID, parseErr := uuid.Parse(strID)
		if parseErr != nil {
			log.Printf("❌ [GetUserID] uuid.Parse FAILED: %v", parseErr)
			return uuid.Nil, fiber.NewError(400, "Invalid user ID format")
		}
		log.Printf("✅ [GetUserID] Successfully parsed UUID from string: %s (path: %s)", parsedID, requestPath)
		return parsedID, nil
	}
	
	// If we get here, userID is neither UUID nor string - this is unexpected
	log.Printf("❌ [GetUserID] Unexpected userID type: %T (path: %s)", userID, requestPath)
	return uuid.Nil, fiber.NewError(500, "Internal server error - invalid user ID type")
}

// GetUsername extracts username from context
func GetUsername(c *fiber.Ctx) string {
	username := c.Locals("username")
	if username == nil {
		return ""
	}

	name, ok := username.(string)
	if !ok {
		return ""
	}

	return name
}
