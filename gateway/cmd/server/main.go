package main

import (
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"gateway/pkg/config"
	"gateway/pkg/middleware"
	"gateway/pkg/routes"

	"github.com/gofiber/fiber/v2"
)

func main() {
	// Load configuration
	cfg := config.LoadConfig()

	// Initialize JWKS client for JWT verification
	log.Printf("[GATEWAY] Initializing JWT authentication...")
	if err := middleware.InitJWKS(); err != nil {
		log.Fatalf("[GATEWAY] Failed to initialize JWKS: %v", err)
	}

	// Setup graceful shutdown
	go func() {
		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
		<-sigChan
		log.Printf("[GATEWAY] Shutting down gracefully...")
		middleware.ShutdownJWKS()
		os.Exit(0)
	}()

	// Initialize Fiber app
	app := fiber.New(fiber.Config{
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
	})

	// Setup all routes
	routes.SetupRoutes(app, cfg)

	// Start server
	log.Printf("[GATEWAY] Starting server on port %s", cfg.Port)
	log.Printf("[GATEWAY] SERVICE_A_URL=%s", cfg.ServiceAURL)
	log.Printf("[GATEWAY] SERVICE_B_URL=%s", cfg.ServiceBURL)
	log.Fatal(app.Listen(":" + cfg.Port))
}
