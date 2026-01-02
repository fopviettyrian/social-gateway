package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"custom-backend/configs"
	"custom-backend/internal/auth"
	"custom-backend/internal/cache"
	"custom-backend/internal/database"
	"custom-backend/internal/jwtutil"
	"custom-backend/internal/models"
	"custom-backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/websocket/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

type WebSocketHandler struct {
	db          *database.Database
	cache       *cache.Cache
	config      *configs.Config
	ticketStore *services.TicketStore
}

func NewWebSocketHandler(db *database.Database, cache *cache.Cache, config *configs.Config, ticketStore *services.TicketStore) *WebSocketHandler {
	return &WebSocketHandler{
		db:          db,
		cache:       cache,
		config:      config,
		ticketStore: ticketStore,
	}
}

// WebSocket сообщения
type WSMessage struct {
	Type    string      `json:"type"`
	Payload interface{} `json:"payload"`
}

// Клиент WebSocket
type Client struct {
	UserID     uuid.UUID
	Connection *websocket.Conn
	Send       chan WSMessage
	closed     atomic.Bool // Atomic flag to prevent multiple closes
	closeOnce  sync.Once   // Ensure Close() is called only once
}

// Close safely closes the WebSocket connection exactly once
func (c *Client) Close() {
	c.closeOnce.Do(func() {
		c.closed.Store(true)
		close(c.Send)           // Close channel first
		c.Connection.Close()    // Then close connection
		log.Printf("[WebSocket] Connection safely closed for user %s", c.UserID)
	})
}

// Менеджер WebSocket подключений
type Hub struct {
	clients    map[uuid.UUID]map[*Client]bool // userID -> множество клиентов
	register   chan *Client
	unregister chan *Client
	cache      *cache.Cache
}

var hub *Hub

func InitWebSocketHub(cache *cache.Cache) {
	hub = &Hub{
		clients:    make(map[uuid.UUID]map[*Client]bool),
		register:   make(chan *Client),
		unregister: make(chan *Client),
		cache:      cache,
	}
	go hub.run()
}

func (h *Hub) run() {
	for {
		select {
		case client := <-h.register:
			// Регистрация нового клиента
			if h.clients[client.UserID] == nil {
				h.clients[client.UserID] = make(map[*Client]bool)
			}
			h.clients[client.UserID][client] = true
			log.Printf("WebSocket client connected for user %s", client.UserID)

		case client := <-h.unregister:
			// Отключение клиента
			if clients, ok := h.clients[client.UserID]; ok {
				if _, ok := clients[client]; ok {
					delete(clients, client)
					// NOTE: Do NOT close(client.Send) here!
					// Channel closure is handled by Client.Close() which is already called by readPump/writePump
					if len(clients) == 0 {
						delete(h.clients, client.UserID)
					}
					log.Printf("WebSocket client disconnected for user %s", client.UserID)
				}
			}
		}
	}
}

// Отправка уведомления конкретному пользователю
func (h *Hub) SendToUser(userID uuid.UUID, message WSMessage) {
	if clients, ok := h.clients[userID]; ok {
		for client := range clients {
			select {
			case client.Send <- message:
			default:
				// Channel full, close client safely using Close() method
				delete(clients, client)
				go client.Close() // Run async to avoid blocking Hub
			}
		}
	}
}

// WebSocket endpoint handler with proper upgrade flow
func (h *WebSocketHandler) HandleWebSocket(c *fiber.Ctx) error {
	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	log.Printf("🔌 [WebSocket] NEW CONNECTION ATTEMPT")
	log.Printf("🔌 [WebSocket] Client IP: %s", c.IP())
	log.Printf("🔌 [WebSocket] Protocol: %s", c.Protocol())
	log.Printf("🔌 [WebSocket] Path: %s", c.Path())
	log.Printf("🔌 [WebSocket] Host: %s", c.Hostname())
	log.Printf("🔌 [WebSocket] Method: %s", c.Method())

	// Логируем все релевантные заголовки
	log.Printf("🔌 [WebSocket] Headers:")
	log.Printf("   Upgrade: %s", c.Get("Upgrade"))
	log.Printf("   Connection: %s", c.Get("Connection"))
	log.Printf("   Sec-WebSocket-Version: %s", c.Get("Sec-WebSocket-Version"))
	log.Printf("   Sec-WebSocket-Key: %s", c.Get("Sec-WebSocket-Key"))
	log.Printf("   Sec-WebSocket-Protocol: %s", c.Get("Sec-WebSocket-Protocol"))
	log.Printf("   Origin: %s", c.Get("Origin"))
	log.Printf("   User-Agent: %s", c.Get("User-Agent"))

	// ALB заголовки (если есть)
	xForwardedFor := c.Get("X-Forwarded-For")
	xForwardedProto := c.Get("X-Forwarded-Proto")
	xForwardedPort := c.Get("X-Forwarded-Port")
	if xForwardedFor != "" {
		log.Printf("   X-Forwarded-For: %s", xForwardedFor)
		log.Printf("   X-Forwarded-Proto: %s", xForwardedProto)
		log.Printf("   X-Forwarded-Port: %s", xForwardedPort)
	}

	// Проверяем, является ли запрос WebSocket
	if !websocket.IsWebSocketUpgrade(c) {
		log.Printf("❌ [WebSocket] Not a WebSocket upgrade request")
		log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		return fiber.ErrUpgradeRequired
	}

	// 🎫 NEW: TICKET AUTHENTICATION (preferred for Safari compatibility)
	// Check if ticket is provided in query (short, one-time, no long JWT in URL)
	ticketParam := c.Query("ticket")
	if ticketParam != "" && h.ticketStore != nil {
		log.Printf("🎫 [WebSocket] TICKET AUTH - Validating ticket: %s...", safeTicketPrefix(ticketParam))
		
		// Validate and consume ticket (one-time use)
		ticketData, valid := h.ticketStore.ValidateAndConsume(ticketParam)
		if !valid {
			log.Printf("❌ [WebSocket] INVALID/EXPIRED TICKET - Connection rejected")
			log.Printf("   Ticket: %s...", safeTicketPrefix(ticketParam))
			log.Printf("   Reason: Ticket not found, expired, or already consumed")
			log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
			return c.Status(403).JSON(fiber.Map{"error": "Invalid or expired ticket"})
		}

		log.Printf("✅ [WebSocket] TICKET VALIDATED - User: %s", ticketData.UserID)

		// Create claims from ticket data
		claims := &auth.JWTClaims{
			UserID: ticketData.UserID,
			// Email and other fields can be fetched from DB if needed
			// For now, just UserID is sufficient for WS session
		}

		// Store claims in context
		c.Locals("claims", claims)
		c.Locals("auth_method", "ticket")
		
		log.Printf("✅ [WebSocket] TICKET AUTH OK - Allowing upgrade for User: %s", claims.UserID)
		log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

		// Proceed to upgrade (reuse existing upgrade code below)
		return websocket.New(func(conn *websocket.Conn) {
			h.wsHandler(conn)
		}, websocket.Config{
			EnableCompression: true,
			HandshakeTimeout:  10 * time.Second,
			ReadBufferSize:    1024,
			WriteBufferSize:   1024,
		})(c)
	}

	// FALLBACK: Original JWT token authentication (for backward compatibility)
	log.Printf("🔐 [WebSocket] FALLBACK TO JWT TOKEN AUTH")
	
	// Extract token from multiple sources
	var token string
	var tokenSource string

	// 1. Check HttpOnly cookie first (most secure)
	token = c.Cookies("access_token")
	if token != "" {
		tokenSource = "cookie"
		log.Printf("✅ [WebSocket] Token found in cookie")
	}

	// 2. Check Authorization header
	if token == "" {
		authHeader := c.Get("Authorization")
		if authHeader != "" && len(authHeader) > 7 && authHeader[:7] == "Bearer " {
			token = authHeader[7:]
			tokenSource = "header"
			log.Printf("✅ [WebSocket] Token found in Authorization header")
		}
	}

	// 3. Check query parameter (for compatibility)
	if token == "" {
		token = c.Query("token")
		if token != "" {
			tokenSource = "query"
			log.Printf("✅ [WebSocket] Token found in query param")
		}
	}

	if token == "" {
		log.Printf("❌ [WebSocket] NO TOKEN PROVIDED - Connection rejected")
		log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		return c.Status(401).JSON(fiber.Map{"error": "Missing token"})
	}

	log.Printf("🔌 [WebSocket] Token source: %s", tokenSource)

	// Validate token - support both RS256 and HS256
	var claims *auth.JWTClaims
	var err error

	// Try RS256 validation first (for OAuth tokens)
	jwtCfg, loadErr := jwtutil.LoadFromEnv()
	if loadErr == nil && jwtCfg != nil {
		log.Printf("🔐 [WebSocket] Trying RS256 validation")
		customClaims, rsErr := jwtutil.ParseAndValidate(jwtCfg, token)
		if rsErr == nil {
			// RS256 token validated successfully
			log.Printf("✅ [WebSocket] RS256 token validated - User: %s", customClaims.UserID)
			
			// Convert jwtutil claims to auth.JWTClaims
			userID, _ := uuid.Parse(customClaims.UserID)
			claims = &auth.JWTClaims{
				UserID:   userID,
				Username: customClaims.Email, // Use email as username for OAuth
				Email:    customClaims.Email,
				Role:     customClaims.Role,
			}
			err = nil
		} else {
			log.Printf("⚠️  [WebSocket] RS256 validation failed: %v, trying HS256 fallback", rsErr)
			err = rsErr
		}
	} else {
		log.Printf("⚠️  [WebSocket] jwtutil config not available, skipping RS256: %v", loadErr)
	}

	// Fallback to HS256 validation if RS256 failed or not available
	if claims == nil {
		log.Printf("🔐 [WebSocket] Trying HS256 validation")
		claims, err = auth.ValidateAccessToken(token, h.config.JWT.AccessSecret)
		if err != nil {
			log.Printf("❌ [WebSocket] HS256 validation failed: %v", err)
			log.Printf("❌ [WebSocket] Both RS256 and HS256 validation failed")
			log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
			return c.Status(401).JSON(fiber.Map{"error": "Invalid token"})
		}
		log.Printf("✅ [WebSocket] HS256 token validated - User: %s", claims.UserID)
	}

	// CRITICAL: Store claims in parent Fiber context BEFORE calling websocket.New
	c.Locals("claims", claims)
	c.Locals("token_source", tokenSource)
	
	log.Printf("✅ [WebSocket] AUTH OK - Allowing upgrade for User: %s, Email: %s", claims.UserID, claims.Email)
	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	// Now call websocket.New WITHOUT Filter (auth already done)
	return websocket.New(func(conn *websocket.Conn) {
		h.wsHandler(conn)
	}, websocket.Config{
		// No Filter needed - authentication already done above
		EnableCompression: true,
		HandshakeTimeout:  10 * time.Second,
		ReadBufferSize:    1024,
		WriteBufferSize:   1024,
	})(c)
}

// Обработчик WebSocket соединения (called after successful upgrade)
func (h *WebSocketHandler) wsHandler(conn *websocket.Conn) {
	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	log.Printf("✅ [WebSocket] HANDLER ENTERED - Connection upgraded successfully")
	log.Printf("   Remote Address: %s", conn.RemoteAddr())
	log.Printf("   Local Address: %s", conn.LocalAddr())

	// Получаем claims из контекста (set by HandleWebSocket before upgrade)
	claimsInterface := conn.Locals("claims")
	if claimsInterface == nil {
		log.Printf("❌ [WebSocket] NO CLAIMS IN CONTEXT")
		log.Printf("   This should never happen - token was validated before upgrade")
		log.Printf("   Closing connection gracefully")
		log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(4001, "Authentication failed"))
		conn.Close()
		return
	}

	claims, ok := claimsInterface.(*auth.JWTClaims)
	if !ok {
		log.Printf("❌ [WebSocket] INVALID CLAIMS TYPE: %T", claimsInterface)
		log.Printf("   Expected: *auth.JWTClaims")
		log.Printf("   Closing connection gracefully")
		log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(4001, "Authentication failed"))
		conn.Close()
		return
	}

	tokenSource := conn.Locals("token_source")
	log.Printf("✅ [WebSocket] CONNECTION ESTABLISHED")
	log.Printf("   User ID: %s", claims.UserID)
	log.Printf("   Email: %s", claims.Email)
	log.Printf("   Token Source: %v", tokenSource)
	log.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	// Создаем клиента
	client := &Client{
		UserID:     claims.UserID,
		Connection: conn,
		Send:       make(chan WSMessage, 256),
	}

	// Регистрируем клиента
	hub.register <- client

	// Создаем контекст для WebSocket соединения
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Подписываемся на Redis канал пользователя
	pubsub := h.cache.Client.Subscribe(
		ctx,
		fmt.Sprintf("notifications:%s", claims.UserID),
	)
	defer pubsub.Close()

	// Запускаем горутины для чтения и записи
	go client.writePump()
	go client.readPump(pubsub, cancel)

	// Отправляем приветственное сообщение
	client.Send <- WSMessage{
		Type: "connected",
		Payload: map[string]interface{}{
			"message": "Connected to notification stream",
			"userId":  claims.UserID,
		},
	}

	// Ждем завершения контекста
	<-ctx.Done()

	// Отключаем клиента
	hub.unregister <- client
}

// Чтение сообщений от клиента (ping/pong)
func (c *Client) readPump(pubsub *redis.PubSub, cancel context.CancelFunc) {
	defer func() {
		cancel()
		c.Close() // Use safe Close() method instead of direct connection close
	}()

	c.Connection.SetReadDeadline(time.Now().Add(60 * time.Second))
	c.Connection.SetPongHandler(func(string) error {
		log.Printf("[WebSocket] Received pong from user %s", c.UserID)
		c.Connection.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})

	// Также слушаем сообщения от клиента
	go func() {
		for {
			mt, message, err := c.Connection.ReadMessage()
			if err != nil {
				if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
					log.Printf("[WebSocket] Read error for user %s: %v", c.UserID, err)
				}
				cancel() // Отменяем контекст при ошибке
				return
			}

			log.Printf("[WebSocket] Received message from user %s, type: %d, data: %s", c.UserID, mt, string(message))

			// Обрабатываем различные типы сообщений
			if mt == websocket.PongMessage {
				c.Connection.SetReadDeadline(time.Now().Add(60 * time.Second))
			} else if mt == websocket.TextMessage {
				// Обрабатываем текстовые сообщения
				var msg map[string]interface{}
				if err := json.Unmarshal(message, &msg); err == nil {
					log.Printf("[WebSocket] Parsed message from user %s: %+v", c.UserID, msg)
				}
			}
		}
	}()

	// Слушаем сообщения из Redis
	log.Printf("[WebSocket] Subscribing to Redis channel for user %s", c.UserID)
	ch := pubsub.Channel()
	for msg := range ch {
		log.Printf("[WebSocket] Received Redis message for user %s: %s", c.UserID, msg.Payload)

		// Парсим уведомление из Redis
		var notification models.Notification
		if err := json.Unmarshal([]byte(msg.Payload), &notification); err != nil {
			log.Printf("[WebSocket] Failed to unmarshal notification for user %s: %v", c.UserID, err)
			continue
		}

		// Prepare payload with from_user data for frontend
		payload := map[string]interface{}{
			"id":         notification.ID,
			"user_id":    notification.UserID,
			"post_id":    notification.PostID,
			"created_at": notification.CreatedAt,
		}

		// Include from_user data if available
		if notification.FromUser != nil {
			payload["from_user"] = map[string]interface{}{
				"id":           notification.FromUser.ID,
				"username":     notification.FromUser.Username,
				"display_name": notification.FromUser.DisplayName,
				"avatar":       notification.FromUser.AvatarURL,
				"avatar_url":   notification.FromUser.AvatarURL,
				"verified":     notification.FromUser.Verified,
			}
		}

		// Include post data if available
		if notification.Post != nil {
			payload["post"] = notification.Post
		}

		// Send with notification type (like, comment_like, reply, etc.)
		wsMsg := WSMessage{
			Type:    notification.Type, // Use notification type directly (like, comment_like, reply, etc.)
			Payload: payload,
		}

		select {
		case c.Send <- wsMsg:
			log.Printf("[WebSocket] Sent %s notification to user %s from user %v", 
				notification.Type, c.UserID, notification.FromUserID)
		default:
			log.Printf("[WebSocket] Failed to send notification to user %s - channel full", c.UserID)
		}
	}
}

// Отправка сообщений клиенту
func (c *Client) writePump() {
	ticker := time.NewTicker(30 * time.Second)
	defer func() {
		// Panic recovery to prevent one client from crashing the server
		if r := recover(); r != nil {
			log.Printf("[WebSocket] PANIC RECOVERED in writePump for user %s: %v", c.UserID, r)
		}
		ticker.Stop()
		c.Close() // Use safe Close() method
	}()

	for {
		// Check if connection is already closed before any operation
		if c.closed.Load() {
			log.Printf("[WebSocket] writePump detected closed flag for user %s, exiting", c.UserID)
			return
		}

		select {
		case message, ok := <-c.Send:
			// Check closed flag again
			if c.closed.Load() {
				return
			}
			
			if !ok {
				// Channel closed
				log.Printf("[WebSocket] Send channel closed for user %s", c.UserID)
				return
			}

			c.Connection.SetWriteDeadline(time.Now().Add(10 * time.Second))
			log.Printf("[WebSocket] Sending message to user %s: %+v", c.UserID, message)

			if err := c.Connection.WriteJSON(message); err != nil {
				log.Printf("[WebSocket] Write error for user %s: %v", c.UserID, err)
				return
			}

			log.Printf("[WebSocket] Message sent successfully to user %s", c.UserID)

		case <-ticker.C:
			// Check closed flag before ping
			if c.closed.Load() {
				return
			}

			c.Connection.SetWriteDeadline(time.Now().Add(10 * time.Second))
			log.Printf("[WebSocket] Sending ping to user %s", c.UserID)
			if err := c.Connection.WriteMessage(websocket.PingMessage, nil); err != nil {
				log.Printf("[WebSocket] Ping error for user %s: %v", c.UserID, err)
				return
			}
		}
	}
}

// PublishNotification has been moved to internal/websocket/publisher.go
// to avoid import cycles between api and services packages

// safeTicketPrefix returns first 6 chars of ticket for safe logging
func safeTicketPrefix(ticket string) string {
	if len(ticket) > 6 {
		return ticket[:6]
	}
	return ticket
}
