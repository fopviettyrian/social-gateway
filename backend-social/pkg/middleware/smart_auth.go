package middleware

import (
	"log"

	"custom-backend/configs"

	"github.com/gofiber/fiber/v2"
)

// SmartAuthMiddleware automatically chooses between gateway headers and JWT validation
// Priority:
// 1. If X-User-ID header exists -> use GatewayAuthMiddleware (fast, gateway already validated)
// 2. Otherwise -> use JWTMiddleware (backward compatibility, direct backend access)
//
// This provides:
// - ✅ Performance: No JWT re-validation when coming from gateway
// - ✅ Backward compatibility: Direct backend access still works
// - ✅ Flexibility: Supports both gateway and direct access patterns
func SmartAuthMiddleware(config *configs.Config) fiber.Handler {
	gatewayAuth := GatewayAuthMiddleware()
	jwtAuth := JWTMiddleware(config)
	
	return func(c *fiber.Ctx) error {
		requestPath := c.Path()
		requestMethod := c.Method()
		
		// Check if request comes from gateway (has X-User-ID header)
		if c.Get("X-User-ID") != "" {
			log.Printf("🚀 [SmartAuth] %s %s - Using GATEWAY auth (X-User-ID present)", requestMethod, requestPath)
			return gatewayAuth(c)
		}
		
		// Fallback to JWT validation for direct backend access
		log.Printf("🔐 [SmartAuth] %s %s - Using JWT auth (no gateway headers)", requestMethod, requestPath)
		return jwtAuth(c)
	}
}

// OptionalSmartAuthMiddleware - optional version that allows anonymous access
// Priority:
// 1. If X-User-ID header exists -> use OptionalGatewayAuthMiddleware
// 2. Otherwise -> use OptionalJWTMiddleware
// 3. If both fail -> continue as anonymous
func OptionalSmartAuthMiddleware(config *configs.Config) fiber.Handler {
	optionalGatewayAuth := OptionalGatewayAuthMiddleware()
	optionalJwtAuth := OptionalJWTMiddleware(config)
	
	return func(c *fiber.Ctx) error {
		requestPath := c.Path()
		requestMethod := c.Method()
		
		// Check if request comes from gateway
		if c.Get("X-User-ID") != "" {
			log.Printf("🚀 [OptionalSmartAuth] %s %s - Using GATEWAY auth (X-User-ID present)", requestMethod, requestPath)
			return optionalGatewayAuth(c)
		}
		
		// Check if JWT token is present
		authHeader := c.Get("Authorization")
		refreshCookie := c.Cookies("refresh_token")
		
		if authHeader != "" || refreshCookie != "" {
			log.Printf("🔐 [OptionalSmartAuth] %s %s - Using JWT auth (token present)", requestMethod, requestPath)
			return optionalJwtAuth(c)
		}
		
		// No auth provided, continue as anonymous
		log.Printf("👤 [OptionalSmartAuth] %s %s - Continuing as anonymous", requestMethod, requestPath)
		return c.Next()
	}
}
