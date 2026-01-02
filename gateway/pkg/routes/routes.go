package routes

import (
	"log"

	"gateway/pkg/config"
	"gateway/pkg/handler"
	"gateway/pkg/middleware"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/websocket/v2"
)

// SetupRoutes configures all routes and middleware for the gateway
func SetupRoutes(app *fiber.App, cfg *config.Config) {
	// CORS middleware - MUST be before routes
	log.Printf("[GATEWAY] CORS enabled for origins: %s", cfg.AllowedOrigins)
	app.Use(cors.New(cors.Config{
		AllowOrigins:     cfg.AllowedOrigins,
		AllowHeaders:     "Origin, Content-Type, Accept, Authorization",
		AllowMethods:     "GET, POST, PUT, DELETE, PATCH, OPTIONS",
		AllowCredentials: true,
	}))

	// PUBLIC ROUTES (no JWT required)
	// Health check endpoint
	app.Get("/healthz", func(c *fiber.Ctx) error {
		log.Printf("[GATEWAY] GET /healthz -> 200 OK")
		return c.JSON(fiber.Map{
			"ok":      true,
			"service": "gateway",
		})
	})

	// HYBRID ROUTES (Optional JWT - works for both authenticated and anonymous users)
	// Proxy to service-a (strip /api/a prefix) - OPTIONAL AUTH
	// Supports public endpoints (auth, posts, search) and authenticated endpoints
	app.All("/api/a/*", middleware.OptionalJWTMiddleware, middleware.SetUserHeaders, func(c *fiber.Ctx) error {
		return handler.ProxyRequest(c, cfg.ServiceAURL, "/api/a")
	})

	// Proxy to service-a for social endpoints (strip /social prefix) - OPTIONAL AUTH
	app.All("/social/*", middleware.OptionalJWTMiddleware, middleware.SetUserHeaders, func(c *fiber.Ctx) error {
		return handler.ProxySocialRequest(c, cfg.ServiceAURL)
	})

	// PROTECTED ROUTES (JWT required)
	// Proxy to service-b (strip /api/b prefix) - REQUIRED AUTH
	app.All("/api/b/*", middleware.JWTMiddleware, middleware.SetUserHeaders, func(c *fiber.Ctx) error {
		return handler.ProxyRequest(c, cfg.ServiceBURL, "/api/b")
	})

	// PAYMENTS ROUTES (Optional JWT - for marketplace payments)
	// Proxy to service-b payments endpoints (strip /api/payments prefix) - OPTIONAL AUTH
	app.All("/api/payments/*", middleware.OptionalJWTMiddleware, middleware.SetUserHeaders, func(c *fiber.Ctx) error {
		return handler.ProxyRequest(c, cfg.ServiceBURL, "/api/payments")
	})

	// WEBSOCKET ROUTES (Optional JWT)
	// WebSocket upgrade middleware - check if request is WebSocket upgrade and capture path
	app.Use("/ws", func(c *fiber.Ctx) error {
		if websocket.IsWebSocketUpgrade(c) {
			// Store the full path in locals before upgrade
			c.Locals("wsFullPath", c.Path())
			return c.Next()
		}
		return fiber.ErrUpgradeRequired
	})

	// WebSocket proxy to service-a (NO prefix stripping for WebSocket)
	app.Get("/ws/*", websocket.New(func(c *websocket.Conn) {
		handler.ProxyWebSocket(c, cfg.ServiceAURL)
	}))

	// Log configured routes
	log.Printf("[GATEWAY] Routes configured:")
	log.Printf("[GATEWAY] JWT Authentication: HYBRID MODE")
	log.Printf("[GATEWAY] - Optional JWT (public + auth): /api/a/*, /social/*, /api/payments/*")
	log.Printf("[GATEWAY] - Required JWT (protected): /api/b/*")
	log.Printf("[GATEWAY] - WebSocket (public): /ws/*")
	log.Printf("[GATEWAY] - Public (no JWT): /healthz")
}
