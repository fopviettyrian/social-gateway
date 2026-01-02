package handler

import (
	"log"
	"strings"

	"github.com/gofiber/websocket/v2"
	fastws "github.com/fasthttp/websocket"
)

// ProxyWebSocket proxies WebSocket connections to upstream services
func ProxyWebSocket(clientConn *websocket.Conn, upstreamURL string) {
	defer clientConn.Close()

	// Get full path from locals (set by middleware before upgrade)
	fullPath, ok := clientConn.Locals("wsFullPath").(string)
	if !ok || fullPath == "" {
		log.Printf("[GATEWAY] WebSocket: Failed to get full path from locals")
		clientConn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseInternalServerErr, "Invalid path"))
		return
	}
	
	ticket := clientConn.Query("ticket")
	
	// Build backend WebSocket URL (preserve full path)
	backendWSURL := strings.Replace(upstreamURL, "http://", "ws://", 1)
	backendWSURL = strings.Replace(backendWSURL, "https://", "wss://", 1)
	fullURL := backendWSURL + fullPath
	if ticket != "" {
		fullURL += "?ticket=" + ticket
	}

	log.Printf("[GATEWAY] WebSocket: Client connected, proxying to %s", fullURL)

	// Connect to backend WebSocket using fasthttp websocket dialer
	dialer := fastws.DefaultDialer
	backendConn, _, err := dialer.Dial(fullURL, nil)
	if err != nil {
		log.Printf("[GATEWAY] WebSocket: Failed to connect to backend: %v", err)
		clientConn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseInternalServerErr, "Backend connection failed"))
		return
	}
	defer backendConn.Close()

	log.Printf("[GATEWAY] WebSocket: Backend connected successfully")

	// Create channels for coordinating goroutines
	done := make(chan struct{})
	
	// Forward messages from client to backend
	go func() {
		defer close(done)
		for {
			messageType, message, err := clientConn.ReadMessage()
			if err != nil {
				if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseNormalClosure) {
					log.Printf("[GATEWAY] WebSocket: Client read error: %v", err)
				}
				return
			}
			
			if err := backendConn.WriteMessage(messageType, message); err != nil {
				log.Printf("[GATEWAY] WebSocket: Backend write error: %v", err)
				return
			}
		}
	}()

	// Forward messages from backend to client
	go func() {
		for {
			messageType, message, err := backendConn.ReadMessage()
			if err != nil {
				if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseNormalClosure) {
					log.Printf("[GATEWAY] WebSocket: Backend read error: %v", err)
				}
				return
			}
			
			if err := clientConn.WriteMessage(messageType, message); err != nil {
				log.Printf("[GATEWAY] WebSocket: Client write error: %v", err)
				return
			}
		}
	}()

	// Wait for connection to close
	<-done
	log.Printf("[GATEWAY] WebSocket: Connection closed")
}
