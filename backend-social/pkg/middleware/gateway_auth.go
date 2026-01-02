package middleware

import (
	"log"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// GatewayAuthMiddleware reads user info from headers set by API Gateway
// Gateway validates JWT and sets: X-User-ID, X-User-Role, X-User-Email
// This is more efficient than re-validating JWT in backend
func GatewayAuthMiddleware() fiber.Handler {
	return func(c *fiber.Ctx) error {
		requestPath := c.Path()
		requestMethod := c.Method()
		
		log.Printf("🔐 [GatewayAuth] %s %s - Reading gateway headers", requestMethod, requestPath)
		
		userIDHeader := c.Get("X-User-ID")
		
		if userIDHeader == "" {
			log.Printf("❌ [GatewayAuth] No X-User-ID header - request not from gateway")
			return c.Status(401).JSON(fiber.Map{
				"error": "Unauthorized - missing user headers",
			})
		}
		
		userID, err := uuid.Parse(userIDHeader)
		if err != nil {
			log.Printf("❌ [GatewayAuth] Invalid X-User-ID format: %s (error: %v)", userIDHeader, err)
			return c.Status(401).JSON(fiber.Map{
				"error": "Unauthorized - invalid user ID",
			})
		}
		
		// Get optional headers
		role := c.Get("X-User-Role")
		email := c.Get("X-User-Email")
		sessionID := c.Get("X-Session-ID")
		
		// Set into context (same format as JWT middleware for compatibility)
		c.Locals("userID", userID)
		c.Locals("role", role)
		c.Locals("email", email)
		
		// Parse session ID if present
		if sessionID != "" {
			if sid, err := uuid.Parse(sessionID); err == nil {
				c.Locals("sessionID", sid)
			}
		}
		
		log.Printf("✅ [GatewayAuth] User authenticated - ID: %s, Role: %s, Email: %s, Path: %s", 
			userID, role, email, requestPath)
		
		return c.Next()
	}
}

// OptionalGatewayAuthMiddleware reads headers if present, allows anonymous if not
// Use this for public endpoints that work better with user context (e.g., personalized feeds)
func OptionalGatewayAuthMiddleware() fiber.Handler {
	return func(c *fiber.Ctx) error {
		requestPath := c.Path()
		requestMethod := c.Method()
		
		log.Printf("🔐 [OptionalGatewayAuth] %s %s - Checking gateway headers", requestMethod, requestPath)
		
		userIDHeader := c.Get("X-User-ID")
		
		if userIDHeader != "" {
			userID, err := uuid.Parse(userIDHeader)
			if err == nil {
				// Valid user ID found
				c.Locals("userID", userID)
				c.Locals("role", c.Get("X-User-Role"))
				c.Locals("email", c.Get("X-User-Email"))
				
				// Parse session ID if present
				if sessionID := c.Get("X-Session-ID"); sessionID != "" {
					if sid, err := uuid.Parse(sessionID); err == nil {
						c.Locals("sessionID", sid)
					}
				}
				
				log.Printf("✅ [OptionalGatewayAuth] User authenticated - ID: %s, Path: %s", userID, requestPath)
			} else {
				log.Printf("⚠️  [OptionalGatewayAuth] Invalid X-User-ID format: %s, continuing as anonymous", userIDHeader)
			}
		} else {
			log.Printf("ℹ️  [OptionalGatewayAuth] No X-User-ID header, continuing as anonymous - Path: %s", requestPath)
		}
		
		return c.Next()
	}
}
