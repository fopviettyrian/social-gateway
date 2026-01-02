package api

import (
	"log"
	"os"

	"custom-backend/internal/auth"

	"github.com/gofiber/fiber/v2"
)

// JWKSHandler handles JWKS endpoint requests
type JWKSHandler struct {
	rs256Signer *auth.RS256Signer
}

// NewJWKSHandler creates a new JWKS handler
func NewJWKSHandler() *JWKSHandler {
	// Check if RS256 is configured
	jwtAlg := os.Getenv("JWT_ALG")
	if jwtAlg != "RS256" {
		log.Println("ℹ️  JWKS endpoint disabled (JWT_ALG != RS256)")
		return &JWKSHandler{rs256Signer: nil}
	}

	// Load RS256 configuration
	privateKeyPEM := os.Getenv("RS256_PRIVATE_PEM")
	if privateKeyPEM == "" {
		log.Println("⚠️  Warning: RS256_PRIVATE_PEM not set, JWKS endpoint will return error")
		return &JWKSHandler{rs256Signer: nil}
	}

	activeKID := os.Getenv("JWT_ACTIVE_KID")
	if activeKID == "" {
		activeKID = "default"
	}

	issuer := os.Getenv("JWT_ISS")
	if issuer == "" {
		issuer = "tyriantrade-auth"
	}

	audience := os.Getenv("JWT_AUD")
	if audience == "" {
		audience = "tyriantrade"
	}

	leewaySeconds := 60
	// Could parse from env if needed

	// Create RS256 signer
	signer, err := auth.NewRS256Signer(auth.RS256Config{
		PrivateKeyPEM: privateKeyPEM,
		ActiveKID:     activeKID,
		Issuer:        issuer,
		Audience:      audience,
		LeewaySeconds: leewaySeconds,
	})
	if err != nil {
		log.Printf("❌ Failed to initialize RS256 signer for JWKS: %v", err)
		return &JWKSHandler{rs256Signer: nil}
	}

	log.Printf("✅ JWKS endpoint initialized (KID: %s)", activeKID)
	return &JWKSHandler{rs256Signer: signer}
}

// GetJWKS returns the JSON Web Key Set
// GET /.well-known/jwks.json
func (h *JWKSHandler) GetJWKS(c *fiber.Ctx) error {
	if h.rs256Signer == nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
			"error": "JWKS not available - RS256 not configured",
		})
	}

	// Generate JWKS from the signer
	jwks, err := h.rs256Signer.GenerateJWKS()
	if err != nil {
		log.Printf("❌ Failed to generate JWKS: %v", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to generate JWKS",
		})
	}

	// Set Cache-Control header for JWKS (cache for 1 hour)
	c.Set("Cache-Control", "public, max-age=3600")
	c.Set("Content-Type", "application/json")

	// Return JWKS
	return c.JSON(jwks)
}
