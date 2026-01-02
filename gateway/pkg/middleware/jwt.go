package middleware

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/MicahParks/keyfunc/v2"
	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
)

var (
	jwksClient *keyfunc.JWKS
	jwksURL    string
)

// InitJWKS initializes the JWKS client
func InitJWKS() error {
	jwksURL = getEnv("JWKS_URL", "http://localhost:8080/.well-known/jwks.json")
	
	log.Printf("[JWT] Initializing JWKS client with URL: %s", jwksURL)
	
	// Create JWKS client with auto-refresh
	options := keyfunc.Options{
		RefreshErrorHandler: func(err error) {
			log.Printf("[JWT] JWKS refresh error: %v", err)
		},
		RefreshInterval:   time.Minute * 5,
		RefreshRateLimit:  time.Minute * 1,
		RefreshTimeout:    time.Second * 10,
		RefreshUnknownKID: true,
	}

	var err error
	jwksClient, err = keyfunc.Get(jwksURL, options)
	if err != nil {
		return fmt.Errorf("failed to get JWKS: %w", err)
	}

	log.Printf("[JWT] JWKS client initialized successfully")
	return nil
}

// Claims represents the JWT claims structure
type Claims struct {
	UserID   string   `json:"user_id"`
	Username string   `json:"username"`
	Email    string   `json:"email"`
	Role     string   `json:"role"`
	Permissions []string `json:"permissions,omitempty"`
	jwt.RegisteredClaims
}

// JWTMiddleware verifies JWT tokens and extracts user claims
func JWTMiddleware(c *fiber.Ctx) error {
	startTime := time.Now()
	
	// Extract token from Authorization header
	authHeader := c.Get("Authorization")
	if authHeader == "" {
		log.Printf("[JWT] Missing Authorization header - Path: %s", c.Path())
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error":   "unauthorized",
			"message": "Missing authorization token",
		})
	}

	// Check for Bearer token format
	parts := strings.Split(authHeader, " ")
	if len(parts) != 2 || parts[0] != "Bearer" {
		log.Printf("[JWT] Invalid Authorization header format - Path: %s", c.Path())
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error":   "unauthorized",
			"message": "Invalid authorization header format",
		})
	}

	tokenString := parts[1]

	// Parse and validate token
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, jwksClient.Keyfunc)
	if err != nil {
		log.Printf("[JWT] Token validation failed: %v - Path: %s", err, c.Path())
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error":   "unauthorized",
			"message": fmt.Sprintf("Invalid token: %v", err),
		})
	}

	// Verify token is valid
	if !token.Valid {
		log.Printf("[JWT] Token is invalid - Path: %s", c.Path())
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error":   "unauthorized",
			"message": "Token is not valid",
		})
	}

	// Extract claims
	claims, ok := token.Claims.(*Claims)
	if !ok {
		log.Printf("[JWT] Failed to extract claims - Path: %s", c.Path())
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error":   "internal_error",
			"message": "Failed to process token claims",
		})
	}

	// Validate issuer if configured
	expectedIssuer := os.Getenv("JWT_ISSUER")
	if expectedIssuer != "" && claims.Issuer != expectedIssuer {
		log.Printf("[JWT] Invalid issuer: got %s, expected %s - Path: %s", claims.Issuer, expectedIssuer, c.Path())
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error":   "unauthorized",
			"message": "Invalid token issuer",
		})
	}

	// Validate audience if configured
	expectedAudience := os.Getenv("JWT_AUDIENCE")
	if expectedAudience != "" {
		validAudience := false
		for _, aud := range claims.Audience {
			if aud == expectedAudience {
				validAudience = true
				break
			}
		}
		if !validAudience {
			log.Printf("[JWT] Invalid audience - Path: %s", c.Path())
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"error":   "unauthorized",
				"message": "Invalid token audience",
			})
		}
	}

	// Store claims in context for next middleware
	c.Locals("userClaims", claims)
	
	duration := time.Since(startTime)
	log.Printf("[JWT] ✓ Token validated for user: %s (ID: %s) - Path: %s - Duration: %v", 
		claims.Username, claims.UserID, c.Path(), duration)

	return c.Next()
}

// OptionalJWTMiddleware validates JWT if present, but allows request to proceed if missing
// This is for routes that work for both authenticated and anonymous users
func OptionalJWTMiddleware(c *fiber.Ctx) error {
	startTime := time.Now()
	
	// Extract token from Authorization header
	authHeader := c.Get("Authorization")
	if authHeader == "" {
		// No token provided - allow anonymous access
		log.Printf("[JWT] No token provided (anonymous access) - Path: %s", c.Path())
		return c.Next()
	}

	// Check for Bearer token format
	parts := strings.Split(authHeader, " ")
	if len(parts) != 2 || parts[0] != "Bearer" {
		// Invalid format but don't block - treat as anonymous
		log.Printf("[JWT] Invalid Authorization header format (anonymous access) - Path: %s", c.Path())
		return c.Next()
	}

	tokenString := parts[1]

	// Parse and validate token
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, jwksClient.Keyfunc)
	if err != nil {
		// Invalid token but don't block - treat as anonymous
		log.Printf("[JWT] Token validation failed (anonymous access): %v - Path: %s", err, c.Path())
		return c.Next()
	}

	// Verify token is valid
	if !token.Valid {
		// Invalid token but don't block - treat as anonymous
		log.Printf("[JWT] Token is invalid (anonymous access) - Path: %s", c.Path())
		return c.Next()
	}

	// Extract claims
	claims, ok := token.Claims.(*Claims)
	if !ok {
		// Can't extract claims but don't block - treat as anonymous
		log.Printf("[JWT] Failed to extract claims (anonymous access) - Path: %s", c.Path())
		return c.Next()
	}

	// Validate issuer if configured
	expectedIssuer := os.Getenv("JWT_ISSUER")
	if expectedIssuer != "" && claims.Issuer != expectedIssuer {
		log.Printf("[JWT] Invalid issuer (anonymous access): got %s, expected %s - Path: %s", claims.Issuer, expectedIssuer, c.Path())
		return c.Next()
	}

	// Validate audience if configured
	expectedAudience := os.Getenv("JWT_AUDIENCE")
	if expectedAudience != "" {
		validAudience := false
		for _, aud := range claims.Audience {
			if aud == expectedAudience {
				validAudience = true
				break
			}
		}
		if !validAudience {
			log.Printf("[JWT] Invalid audience (anonymous access) - Path: %s", c.Path())
			return c.Next()
		}
	}

	// Store claims in context for next middleware
	c.Locals("userClaims", claims)
	c.Locals("authenticated", true)
	
	duration := time.Since(startTime)
	log.Printf("[JWT] ✓ Optional token validated for user: %s (ID: %s) - Path: %s - Duration: %v", 
		claims.Username, claims.UserID, c.Path(), duration)

	return c.Next()
}

// GetUserClaims retrieves user claims from context
func GetUserClaims(c *fiber.Ctx) (*Claims, error) {
	claims, ok := c.Locals("userClaims").(*Claims)
	if !ok {
		return nil, fmt.Errorf("user claims not found in context")
	}
	return claims, nil
}

// IsAuthenticated checks if the request has valid authentication
func IsAuthenticated(c *fiber.Ctx) bool {
	authenticated, ok := c.Locals("authenticated").(bool)
	return ok && authenticated
}

// ShutdownJWKS gracefully shuts down the JWKS client
func ShutdownJWKS() {
	if jwksClient != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		
		jwksClient.EndBackground()
		log.Printf("[JWT] JWKS client shut down")
		
		<-ctx.Done()
	}
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
