package middleware

import (
	"log"
	"strings"

	"github.com/gofiber/fiber/v2"
)

// SetUserHeaders extracts user claims and sets custom headers for backend services
// Works with both required and optional JWT middleware
func SetUserHeaders(c *fiber.Ctx) error {
	// Get user claims from context (set by JWTMiddleware or OptionalJWTMiddleware)
	claims, err := GetUserClaims(c)
	if err != nil {
		// No claims available (anonymous user with OptionalJWT) - skip header injection
		log.Printf("[HEADERS] No user claims available (anonymous request) - Path: %s", c.Path())
		return c.Next()
	}

	// Set custom headers with user information
	c.Request().Header.Set("X-User-ID", claims.UserID)
	c.Request().Header.Set("X-Username", claims.Username)
	c.Request().Header.Set("X-Email", claims.Email)
	c.Request().Header.Set("X-Role", claims.Role)

	// Set permissions as comma-separated string if available
	if len(claims.Permissions) > 0 {
		c.Request().Header.Set("X-Permissions", strings.Join(claims.Permissions, ","))
	}

	// Optional: Set JWT subject if available
	if claims.Subject != "" {
		c.Request().Header.Set("X-Subject", claims.Subject)
	}

	// Optional: Set issuer for audit/logging purposes
	if claims.Issuer != "" {
		c.Request().Header.Set("X-Token-Issuer", claims.Issuer)
	}

	// Indicate to backend that user is authenticated
	c.Request().Header.Set("X-Authenticated", "true")

	log.Printf("[HEADERS] ✓ User headers set - User: %s (ID: %s, Role: %s) - Path: %s", 
		claims.Username, claims.UserID, claims.Role, c.Path())

	return c.Next()
}
