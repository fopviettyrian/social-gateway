# Gateway JWT Authentication - Hướng dẫn Implementation

## 📋 Tổng quan

Gateway này implement JWT authentication với RS256 signature verification sử dụng JWKS (JSON Web Key Set). JWT tokens được verify tại gateway layer, sau đó user information được inject vào custom headers để backend services sử dụng.

---

## 🏗️ Kiến trúc

```
Client Request
     ↓
[Gateway :8888]
     ↓
[JWT Middleware] → Verify RS256 token via JWKS
     ↓
[Headers Middleware] → Inject X-User-* headers
     ↓
[Proxy] → Forward to backend services
     ↓
[Service A :8080] or [Service B :8081]
```

---

## 📦 PHẦN A: JWT Middleware Implementation

### Cấu trúc code đã tạo:

```
gateway/
├── cmd/server/main.go              [MODIFIED] - Apply middleware
├── pkg/
│   └── middleware/
│       ├── jwt.go                  [NEW] - JWT verification
│       └── headers.go              [NEW] - Set user headers
├── go.mod                          [MODIFIED] - Add dependencies
└── go.sum                          [AUTO-GENERATED]
```

### Dependencies đã thêm:

```go
github.com/MicahParks/keyfunc/v2 v2.1.0
github.com/golang-jwt/jwt/v5 v5.3.0
```

### Các features chính:

#### 1. **JWT Verification (`pkg/middleware/jwt.go`)**
- ✅ RS256 signature verification
- ✅ JWKS auto-refresh (mỗi 5 phút)
- ✅ Validate claims: `iss`, `aud`, `exp`, `iat`
- ✅ Extract user info: `user_id`, `username`, `email`, `role`, `permissions`
- ✅ Store claims trong `c.Locals()` context
- ✅ Comprehensive error handling & logging

#### 2. **User Headers Injection (`pkg/middleware/headers.go`)**
- ✅ Extract claims từ context
- ✅ Set custom headers:
  - `X-User-ID`
  - `X-Username`
  - `X-Email`
  - `X-Role`
  - `X-Permissions` (comma-separated)
  - `X-Subject` (optional)
  - `X-Token-Issuer` (optional)

---

## 🔧 PHẦN B: Cấu hình Environment Variables

### Required:
```bash
# JWKS endpoint (default: http://localhost:8080/.well-known/jwks.json)
export JWKS_URL="http://localhost:8080/.well-known/jwks.json"

# Service URLs
export SERVICE_A_URL="http://localhost:8080"
export SERVICE_B_URL="http://localhost:8081"

# Gateway port
export PORT="8888"
```

### Optional (JWT validation):
```bash
# Validate issuer claim
export JWT_ISSUER="https://your-auth-service.com"

# Validate audience claim
export JWT_AUDIENCE="your-api-audience"
```

---

## 🛣️ PHẦN C: Protected vs Public Routes

### Protected Routes (cần JWT token):
```
POST   /api/a/*         → Service A (with JWT + headers)
GET    /api/a/*         → Service A (with JWT + headers)
PUT    /api/a/*         → Service A (with JWT + headers)
DELETE /api/a/*         → Service A (with JWT + headers)

POST   /api/b/*         → Service B (with JWT + headers)
GET    /api/b/*         → Service B (with JWT + headers)
PUT    /api/b/*         → Service B (with JWT + headers)
DELETE /api/b/*         → Service B (with JWT + headers)

ALL    /api/social/*    → Service A (with JWT + headers)
```

### Public Routes (không cần JWT):
```
GET    /healthz         → Health check (no JWT required)
```

---

## 🚀 PHẦN D: Cách chạy Gateway

### 1. Build và chạy:
```bash
cd /Users/work2/Documents/Microservices/gateway

# Build
go build -o bin/gateway cmd/server/main.go

# Run with environment variables
export JWKS_URL="http://localhost:8080/.well-known/jwks.json"
export SERVICE_A_URL="http://localhost:8080"
export SERVICE_B_URL="http://localhost:8081"
export PORT="8888"

./bin/gateway
```

### 2. Hoặc dùng `go run`:
```bash
go run cmd/server/main.go
```

### Expected logs khi start:
```
[GATEWAY] Initializing JWT authentication...
[JWT] Initializing JWKS client with URL: http://localhost:8080/.well-known/jwks.json
[JWT] JWKS client initialized successfully
[GATEWAY] Starting server on port 8888
[GATEWAY] SERVICE_A_URL=http://localhost:8080
[GATEWAY] SERVICE_B_URL=http://localhost:8081
[GATEWAY] JWT Authentication: ENABLED
[GATEWAY] Protected routes: /api/a/*, /api/b/*, /api/social/*
[GATEWAY] Public routes: /healthz
```

---

## 🧪 PHẦN E: Testing JWT Authentication

### Test 1: Public route (không cần JWT)
```bash
curl http://localhost:8888/healthz

# Expected: 200 OK
{
  "ok": true,
  "service": "gateway"
}
```

### Test 2: Protected route WITHOUT token
```bash
curl http://localhost:8888/api/a/users

# Expected: 401 Unauthorized
{
  "error": "unauthorized",
  "message": "Missing authorization token"
}
```

### Test 3: Protected route WITH valid JWT
```bash
curl -H "Authorization: Bearer YOUR_JWT_TOKEN_HERE" \
     http://localhost:8888/api/a/users

# Expected: 200 OK (proxied to Service A)
# Gateway logs:
# [JWT] ✓ Token validated for user: john_doe (ID: 123) - Path: /api/a/users
# [HEADERS] ✓ User headers set - User: john_doe (ID: 123, Role: admin)
# [GATEWAY] GET /api/a/users -> http://localhost:8080/users 200
```

### Test 4: Protected route WITH invalid/expired token
```bash
curl -H "Authorization: Bearer INVALID_TOKEN" \
     http://localhost:8888/api/a/users

# Expected: 401 Unauthorized
{
  "error": "unauthorized",
  "message": "Invalid token: token signature is invalid"
}
```

---

## 📨 PHẦN F: Backend Services Nhận Headers

Backend services (Service A, Service B) sẽ nhận được các headers sau:

```
X-User-ID: 123
X-Username: john_doe
X-Email: john@example.com
X-Role: admin
X-Permissions: read,write,delete
X-Subject: user-subject-id
X-Token-Issuer: https://your-auth-service.com
```

### Example: Service A - Tạo Gateway Auth Middleware

Create file: `service-a/pkg/middleware/gateway_auth.go`

```go
package middleware

import (
	"strings"

	"github.com/gofiber/fiber/v2"
)

// GatewayAuthMiddleware extracts user info from gateway headers
func GatewayAuthMiddleware(c *fiber.Ctx) error {
	// Extract user info from headers
	userID := c.Get("X-User-ID")
	username := c.Get("X-Username")
	email := c.Get("X-Email")
	role := c.Get("X-Role")
	permissions := c.Get("X-Permissions")

	// Validate that essential headers are present
	if userID == "" || username == "" {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "missing_user_info",
			"message": "User information not found in request headers",
		})
	}

	// Parse permissions
	var perms []string
	if permissions != "" {
		perms = strings.Split(permissions, ",")
	}

	// Store in context for handlers to use
	c.Locals("user_id", userID)
	c.Locals("username", username)
	c.Locals("email", email)
	c.Locals("role", role)
	c.Locals("permissions", perms)

	return c.Next()
}

// GetUserID retrieves user ID from context
func GetUserID(c *fiber.Ctx) string {
	if userID, ok := c.Locals("user_id").(string); ok {
		return userID
	}
	return ""
}

// GetUsername retrieves username from context
func GetUsername(c *fiber.Ctx) string {
	if username, ok := c.Locals("username").(string); ok {
		return username
	}
	return ""
}

// GetUserRole retrieves user role from context
func GetUserRole(c *fiber.Ctx) string {
	if role, ok := c.Locals("role").(string); ok {
		return role
	}
	return ""
}

// GetUserPermissions retrieves user permissions from context
func GetUserPermissions(c *fiber.Ctx) []string {
	if perms, ok := c.Locals("permissions").([]string); ok {
		return perms
	}
	return []string{}
}
```

### Example: Service A - Apply middleware trong routes

```go
// service-a/cmd/server/main.go

import (
	"service-a/pkg/middleware"
	"github.com/gofiber/fiber/v2"
)

func main() {
	app := fiber.New()

	// Apply gateway auth middleware to all routes
	app.Use(middleware.GatewayAuthMiddleware)

	// Your existing routes
	app.Get("/users", getUsersHandler)
	app.Post("/posts", createPostHandler)
	
	app.Listen(":8080")
}
```

### Example: Service A - Sử dụng trong handlers

```go
// service-a/internal/handlers/users.go

func getUsersHandler(c *fiber.Ctx) error {
	// Get user info from context (set by gateway auth middleware)
	userID := middleware.GetUserID(c)
	username := middleware.GetUsername(c)
	role := middleware.GetUserRole(c)

	log.Printf("Request from user: %s (ID: %s, Role: %s)", username, userID, role)

	// Your business logic here
	// No need to validate JWT - gateway already did it!
	
	return c.JSON(fiber.Map{
		"users": []string{"user1", "user2"},
		"requested_by": username,
	})
}

func createPostHandler(c *fiber.Ctx) error {
	userID := middleware.GetUserID(c)
	
	// Use userID to set post author
	post := Post{
		AuthorID: userID,
		Title:    c.FormValue("title"),
		Content:  c.FormValue("content"),
	}
	
	// Save post...
	
	return c.JSON(post)
}
```

### Example: Service B - Tương tự

Create file: `service-b/pkg/middleware/gateway_auth.go` (same code as Service A)

Apply middleware trong routes của Service B.

---

## 🔐 PHẦN G: JWT Token Structure

Gateway expects JWT tokens với structure sau:

```json
{
  "user_id": "123",
  "username": "john_doe",
  "email": "john@example.com",
  "role": "admin",
  "permissions": ["read", "write", "delete"],
  "iss": "https://your-auth-service.com",
  "aud": ["your-api-audience"],
  "exp": 1704240000,
  "iat": 1704236400,
  "sub": "user-subject-id"
}
```

### Required claims:
- `user_id` - User's unique identifier
- `username` - User's username
- `email` - User's email
- `role` - User's role (admin, user, etc.)
- `exp` - Token expiration time
- `iat` - Token issued at time

### Optional claims:
- `permissions` - Array of permissions
- `iss` - Issuer (validated if JWT_ISSUER env is set)
- `aud` - Audience (validated if JWT_AUDIENCE env is set)
- `sub` - Subject

---

## 🔄 PHẦN H: Thay đổi Public/Protected Routes

### Để thêm route mới vào PROTECTED:
Edit `cmd/server/main.go`:
```go
// Add JWT + Headers middleware
app.All("/api/new-service/*", middleware.JWTMiddleware, middleware.SetUserHeaders, func(c *fiber.Ctx) error {
	return proxyRequest(c, newServiceURL, "/api/new-service")
})
```

### Để thêm route mới vào PUBLIC:
Edit `cmd/server/main.go`:
```go
// No middleware - public access
app.Get("/api/public/status", func(c *fiber.Ctx) error {
	return c.JSON(fiber.Map{"status": "ok"})
})
```

---

## 📊 PHẦN I: Monitoring & Logging

Gateway logs tất cả authentication attempts:

### Successful authentication:
```
[JWT] ✓ Token validated for user: john_doe (ID: 123) - Path: /api/a/users - Duration: 15ms
[HEADERS] ✓ User headers set - User: john_doe (ID: 123, Role: admin) - Path: /api/a/users
[GATEWAY] GET /api/a/users -> http://localhost:8080/users 200
```

### Failed authentication:
```
[JWT] Missing Authorization header - Path: /api/a/users
[JWT] Token validation failed: token is expired - Path: /api/a/users
[JWT] Invalid issuer: got wrong-issuer, expected correct-issuer - Path: /api/a/users
```

---

## 🛠️ PHẦN J: Troubleshooting

### Issue 1: "Failed to initialize JWKS"
```
Cause: Cannot connect to JWKS endpoint
Solution: 
- Check JWKS_URL is correct
- Ensure auth service is running
- Verify .well-known/jwks.json endpoint is accessible
```

### Issue 2: "Token validation failed: no keys in JWKS"
```
Cause: JWKS endpoint returns empty keys
Solution:
- Check auth service is generating JWKS correctly
- Verify RSA key pair is configured
```

### Issue 3: "Invalid token: token signature is invalid"
```
Cause: Token signed with different key than JWKS provides
Solution:
- Ensure auth service uses same RSA private key
- Check token is not corrupted
- Verify token format is correct
```

### Issue 4: Backend không nhận được headers
```
Cause: Middleware chưa được apply đúng
Solution:
- Check middleware order: JWTMiddleware → SetUserHeaders → Proxy
- Verify headers are being set in gateway logs
- Check backend is reading correct header names (X-User-ID, etc.)
```

---

## ✅ Checklist Implementation Complete

- [x] JWT dependencies added to go.mod
- [x] JWT middleware created (`pkg/middleware/jwt.go`)
- [x] Headers middleware created (`pkg/middleware/headers.go`)
- [x] Main.go updated với JWT middleware
- [x] Protected routes configured
- [x] Public routes configured
- [x] Graceful shutdown implemented
- [x] Environment variables support
- [x] Comprehensive logging
- [x] Error handling

---

## 📚 Next Steps cho Backend Services

1. **Service A**: Tạo `pkg/middleware/gateway_auth.go` (code example ở trên)
2. **Service B**: Tạo `pkg/middleware/gateway_auth.go` (same code)
3. Apply middleware vào routes của từng service
4. Update handlers để sử dụng user info từ `c.Locals()`
5. **Handlers KHÔNG cần thay đổi logic** - chỉ cần đọc user info từ context!

---

## 🎯 Summary

Gateway bây giờ:
- ✅ Verify JWT tokens với RS256 + JWKS
- ✅ Inject user headers vào backend requests
- ✅ Protect routes: `/api/a/*`, `/api/b/*`, `/api/social/*`
- ✅ Keep public routes: `/healthz`
- ✅ Auto-refresh JWKS keys
- ✅ Comprehensive logging & error handling
- ✅ Graceful shutdown
- ✅ Production-ready

Backend services chỉ cần:
- ✅ Đọc headers `X-User-*`
- ✅ KHÔNG cần verify JWT nữa (gateway đã làm)
- ✅ KHÔNG cần thay đổi handlers (chỉ đọc từ context)

**Authentication đã được centralized tại Gateway layer!** 🚀
