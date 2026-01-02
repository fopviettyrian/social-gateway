package handler

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
)

// ProxyRequest proxies HTTP requests to upstream services, stripping the specified prefix
func ProxyRequest(c *fiber.Ctx, upstreamURL string, prefix string) error {
	// Strip prefix from path
	originalPath := c.Path()
	targetPath := strings.TrimPrefix(originalPath, prefix)
	
	// Build upstream URL with query string
	upstreamFullURL := upstreamURL + targetPath
	if c.Request().URI().QueryString() != nil {
		upstreamFullURL += "?" + string(c.Request().URI().QueryString())
	}

	// Create HTTP request with body
	var body io.Reader
	if c.Body() != nil && len(c.Body()) > 0 {
		body = bytes.NewReader(c.Body())
	}
	
	req, err := http.NewRequest(c.Method(), upstreamFullURL, body)
	if err != nil {
		log.Printf("[GATEWAY] %s %s -> ERROR creating request: %v", c.Method(), originalPath, err)
		return c.Status(fiber.StatusInternalServerError).SendString("Gateway error: " + err.Error())
	}

	// Copy headers from incoming request
	c.Request().Header.VisitAll(func(key, value []byte) {
		req.Header.Set(string(key), string(value))
	})

	// Execute request
	client := &http.Client{
		Timeout: 10 * time.Second,
	}
	resp, err := client.Do(req)
	if err != nil {
		log.Printf("[GATEWAY] %s %s -> %s ERROR: %v", c.Method(), originalPath, upstreamFullURL, err)
		return c.Status(fiber.StatusBadGateway).SendString("Upstream error: " + err.Error())
	}
	defer resp.Body.Close()

	// Read response body
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Printf("[GATEWAY] %s %s -> %s ERROR reading response: %v", c.Method(), originalPath, upstreamFullURL, err)
		return c.Status(fiber.StatusBadGateway).SendString("Error reading upstream response")
	}

	// Log the proxy operation
	log.Printf("[GATEWAY] %s %s -> %s %d", c.Method(), originalPath, upstreamFullURL, resp.StatusCode)

	// Copy response headers
	for key, values := range resp.Header {
		for _, value := range values {
			c.Set(key, value)
		}
	}

	// Return response with original status code and body
	return c.Status(resp.StatusCode).Send(respBody)
}

// ProxySocialRequest proxies social endpoint requests to upstream services
func ProxySocialRequest(c *fiber.Ctx, upstreamURL string) error {
	// Strip /social prefix for social endpoints
	originalPath := c.Path()
	targetPath := strings.TrimPrefix(originalPath, "/social")
	
	// Build upstream URL with query string
	upstreamFullURL := upstreamURL + targetPath
	if c.Request().URI().QueryString() != nil {
		upstreamFullURL += "?" + string(c.Request().URI().QueryString())
	}

	// Create HTTP request with body
	var body io.Reader
	if c.Body() != nil && len(c.Body()) > 0 {
		body = bytes.NewReader(c.Body())
	}
	
	req, err := http.NewRequest(c.Method(), upstreamFullURL, body)
	if err != nil {
		log.Printf("[GATEWAY] %s %s -> ERROR creating request: %v", c.Method(), originalPath, err)
		return c.Status(fiber.StatusInternalServerError).SendString("Gateway error: " + err.Error())
	}

	// Copy headers from incoming request
	c.Request().Header.VisitAll(func(key, value []byte) {
		req.Header.Set(string(key), string(value))
	})

	// Execute request
	client := &http.Client{
		Timeout: 10 * time.Second,
	}
	resp, err := client.Do(req)
	if err != nil {
		log.Printf("[GATEWAY] %s %s -> %s ERROR: %v", c.Method(), originalPath, upstreamFullURL, err)
		return c.Status(fiber.StatusBadGateway).SendString("Upstream error: " + err.Error())
	}
	defer resp.Body.Close()

	// Read response body
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Printf("[GATEWAY] %s %s -> %s ERROR reading response: %v", c.Method(), originalPath, upstreamFullURL, err)
		return c.Status(fiber.StatusBadGateway).SendString("Error reading upstream response")
	}

	// Log the proxy operation
	log.Printf("[GATEWAY] %s %s -> %s %d", c.Method(), originalPath, upstreamFullURL, resp.StatusCode)

	// Copy response headers
	for key, values := range resp.Header {
		for _, value := range values {
			c.Set(key, value)
		}
	}

	// Return response with original status code and body
	return c.Status(resp.StatusCode).Send(respBody)
}
