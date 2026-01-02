package api

import (
	"log"

	"custom-backend/internal/auth"
	"custom-backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

// TicketHandler manages WebSocket ticket generation
type TicketHandler struct {
	ticketStore *services.TicketStore
}

// NewTicketHandler creates a new TicketHandler
func NewTicketHandler(ticketStore *services.TicketStore) *TicketHandler {
	return &TicketHandler{
		ticketStore: ticketStore,
	}
}

// GenerateWSTicket генерирует одноразовый ticket для WebSocket подключения
// @Route: POST /api/ws/ticket
// @Auth: JWT middleware (Authorization header or cookie)
func (h *TicketHandler) GenerateWSTicket(c *fiber.Ctx) error {
	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	log.Printf("🎫 [Ticket] GENERATE WS TICKET REQUEST")
	log.Printf("   Client IP: %s", c.IP())
	log.Printf("   User-Agent: %s", truncateUA(c.Get("User-Agent")))
	log.Printf("   Origin: %s", c.Get("Origin"))

	// Получаем claims из context (установлены JWT middleware)
	claimsInterface := c.Locals("claims")
	if claimsInterface == nil {
		log.Printf("❌ [Ticket] No claims in context - JWT middleware not executed")
		log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized - missing authentication",
		})
	}

	claims, ok := claimsInterface.(*auth.JWTClaims)
	if !ok {
		log.Printf("❌ [Ticket] Invalid claims type: %T", claimsInterface)
		log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "Unauthorized - invalid claims",
		})
	}

	log.Printf("✅ [Ticket] User authenticated: %s (email: %s)", claims.UserID, claims.Email)

	// Создаем ticket data
	ticketData := services.TicketData{
		UserID: claims.UserID,
		// TokenUUID и TokenVersion опциональны - используем если есть в claims
		// В текущей реализации JWTClaims они могут отсутствовать
	}

	// Генерируем ticket
	ticket, err := h.ticketStore.GenerateTicket(ticketData)
	if err != nil {
		log.Printf("❌ [Ticket] Failed to generate ticket: %v", err)
		log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to generate ticket",
		})
	}

	log.Printf("✅ [Ticket] Ticket generated successfully: %s... (length: %d chars)",
		ticket[:6], len(ticket))
	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	return c.JSON(fiber.Map{
		"ticket":     ticket,
		"expires_in": 60, // TTL в секундах
	})
}

// truncateUA обрезает User-Agent для логирования
func truncateUA(ua string) string {
	if len(ua) > 60 {
		return ua[:60] + "..."
	}
	return ua
}
