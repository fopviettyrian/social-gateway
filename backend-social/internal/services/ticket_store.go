package services

import (
	"crypto/rand"
	"encoding/base64"
	"log"
	"sync"
	"time"

	"github.com/google/uuid"
)

// TicketData содержит данные, связанные с ticket
type TicketData struct {
	UserID       uuid.UUID
	TokenUUID    string // optional - from JWT claims if available
	TokenVersion string // optional - from JWT claims if available
	CreatedAt    time.Time
}

// TicketStore - in-memory store для временных WS tickets с TTL и one-time consumption
type TicketStore struct {
	mu      sync.RWMutex
	tickets map[string]TicketData
	ttl     time.Duration
}

// NewTicketStore создает новый TicketStore с заданным TTL
func NewTicketStore(ttl time.Duration) *TicketStore {
	store := &TicketStore{
		tickets: make(map[string]TicketData),
		ttl:     ttl,
	}

	// Запускаем фоновый процесс очистки устаревших tickets
	go store.cleanupExpired()

	return store
}

// GenerateTicket создает новый ticket и сохраняет связанные данные
func (s *TicketStore) GenerateTicket(data TicketData) (string, error) {
	// Генерируем 32 случайных байта
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}

	// Кодируем в base64 URL-safe без padding (RawURLEncoding)
	ticket := base64.RawURLEncoding.EncodeToString(bytes)

	// Устанавливаем время создания
	data.CreatedAt = time.Now()

	// Сохраняем ticket
	s.mu.Lock()
	s.tickets[ticket] = data
	s.mu.Unlock()

	// Логируем только prefix (первые 6 символов) для безопасности
	log.Printf("[TicketStore] ✅ Ticket generated: %s... for user %s (expires in %v)",
		ticket[:6], data.UserID, s.ttl)

	return ticket, nil
}

// ValidateAndConsume проверяет ticket, возвращает данные и УДАЛЯЕТ ticket (one-time use)
func (s *TicketStore) ValidateAndConsume(ticket string) (TicketData, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, exists := s.tickets[ticket]
	if !exists {
		log.Printf("[TicketStore] ❌ Ticket not found: %s...", safePrefix(ticket))
		return TicketData{}, false
	}

	// Проверяем TTL
	if time.Since(data.CreatedAt) > s.ttl {
		// Ticket истек
		delete(s.tickets, ticket)
		log.Printf("[TicketStore] ⏰ Ticket expired: %s... for user %s (age: %v)",
			safePrefix(ticket), data.UserID, time.Since(data.CreatedAt))
		return TicketData{}, false
	}

	// Ticket валиден - удаляем его (one-time consumption)
	delete(s.tickets, ticket)
	log.Printf("[TicketStore] ✅ Ticket consumed: %s... for user %s",
		safePrefix(ticket), data.UserID)

	return data, true
}

// cleanupExpired периодически удаляет устаревшие tickets
func (s *TicketStore) cleanupExpired() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		s.mu.Lock()
		now := time.Now()
		cleaned := 0

		for ticket, data := range s.tickets {
			if now.Sub(data.CreatedAt) > s.ttl {
				delete(s.tickets, ticket)
				cleaned++
			}
		}

		if cleaned > 0 {
			log.Printf("[TicketStore] 🧹 Cleanup: removed %d expired tickets", cleaned)
		}

		s.mu.Unlock()
	}
}

// GetStats возвращает статистику store (для мониторинга)
func (s *TicketStore) GetStats() map[string]interface{} {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return map[string]interface{}{
		"active_tickets": len(s.tickets),
		"ttl_seconds":    int(s.ttl.Seconds()),
	}
}

// safePrefix возвращает первые 6 символов для логирования (или меньше если ticket короче)
func safePrefix(ticket string) string {
	if len(ticket) > 6 {
		return ticket[:6]
	}
	return ticket
}
