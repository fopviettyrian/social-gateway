# Optional JWT Authentication - Hybrid Mode Guide

## 🎯 Tổng quan

Gateway hiện hỗ trợ **Hybrid Authentication Mode** với 3 loại routes:

1. **Public Routes** - Không cần JWT token
2. **Optional JWT Routes** - Hoạt động cho cả authenticated và anonymous users
3. **Protected Routes** - BẮT BUỘC phải có JWT token

---

## 🏗️ Kiến trúc Hybrid Mode

```
Client Request
    ↓
┌─────────────────────────────────────────┐
│   Gateway :8888                         │
├─────────────────────────────────────────┤
│                                         │
│  Public Routes (No JWT)                │
│  ├─ /healthz                           │
│                                         │
│  Optional JWT Routes                    │
│  ├─ /api/a/*  → OptionalJWTMiddleware │
│  ├─ /social/* → OptionalJWTMiddleware │
│  │   ↓                                  │
│  │   If JWT present: Validate & inject │
│  │   If JWT missing: Allow anonymous   │
│                                         │
│  Protected Routes (Required JWT)        │
│  ├─ /api/b/*  → JWTMiddleware          │
│      ↓                                  │
│      Must have valid JWT                │
└─────────────────────────────────────────┘
    ↓
[Backend Services]
```

---

## 📋 Routing Configuration

### 1. Public Routes (No JWT)

| Route | Middleware | Description |
|-------|-----------|-------------|
| `/healthz` | None | Gateway health check |

```go
app.Get("/healthz", healthHandler)
```

---

### 2. Optional JWT Routes (Hybrid)

| Route | Middleware | Description |
|-------|-----------|-------------|
| `/api/a/*` | OptionalJWT + SetUserHeaders | Service A - public + auth endpoints |
| `/social/*` | OptionalJWT + SetUserHeaders | Service A - social endpoints |

```go
app.All("/api/a/*", middleware.OptionalJWTMiddleware, middleware.SetUserHeaders, proxyHandler)
app.All("/social/*", middleware.OptionalJWTMiddleware, middleware.SetUserHeaders, proxyHandler)
```

**Behavior:**
- ✅ **With valid JWT**: Validates token, injects user headers (`X-User-ID`, `X-Username`, etc.)
- ✅ **With invalid JWT**: Treats as anonymous (doesn't block request)
- ✅ **Without JWT**: Allows anonymous access (no headers injected)

---

### 3. Protected Routes (Required JWT)

| Route | Middleware | Description |
|-------|-----------|-------------|
| `/api/b/*` | JWTMiddleware + SetUserHeaders | Service B - requires authentication |

```go
app.All("/api/b/*", middleware.JWTMiddleware, middleware.SetUserHeaders, proxyHandler)
```

**Behavior:**
- ✅ **With valid JWT**: Proceeds with user headers
- ❌ **With invalid/missing JWT**: Returns 401 Unauthorized

---

## 🔍 OptionalJWTMiddleware Flow

### Anonymous User (No Token)
```
Client Request: GET /api/a/posts/search
Headers: (no Authorization header)

↓ Gateway Processing:
  1. OptionalJWTMiddleware: No token → Allow anonymous
  2. SetUserHeaders: No claims → Skip header injection
  3. Proxy to Service A without user headers
  
↓ Backend receives:
  GET http://localhost:8080/posts/search
  (No X-User-* headers)
```

### Authenticated User (Valid Token)
```
Client Request: GET /api/a/posts/search
Headers: Authorization: Bearer <VALID_JWT>

↓ Gateway Processing:
  1. OptionalJWTMiddleware: Validates token ✓
  2. SetUserHeaders: Injects X-User-* headers
  3. Proxy to Service A with user headers
  
↓ Backend receives:
  GET http://localhost:8080/posts/search
  Headers:
    X-User-ID: 123
    X-Username: john_doe
    X-Email: john@example.com
    X-Role: admin
    X-Authenticated: true
```

### Anonymous User (Invalid Token)
```
Client Request: GET /api/a/posts/search
Headers: Authorization: Bearer <INVALID_JWT>

↓ Gateway Processing:
  1. OptionalJWTMiddleware: Token invalid → Treat as anonymous
  2. SetUserHeaders: No claims → Skip header injection
  3. Proxy to Service A without user headers
  
↓ Backend receives:
  GET http://localhost:8080/posts/search
  (No X-User-* headers - graceful degradation)
```

---

## 📨 Headers Injected to Backend

### For Authenticated Requests (with valid JWT):

```http
X-User-ID: 123
X-Username: john_doe
X-Email: john@example.com
X-Role: admin
X-Permissions: read,write,delete
X-Subject: user-subject-id
X-Token-Issuer: https://your-auth-service.com
X-Authenticated: true
```

### For Anonymous Requests (no/invalid JWT):

```http
(No X-User-* headers present)
```

**Backend can check:** If `X-Authenticated: true` header exists, user is authenticated.

---

## 🎯 Use Cases Supported

### ✅ Public Content Access
```bash
# Anonymous user browsing public posts
curl http://localhost:8888/api/a/posts/search?q=bitcoin

# Works! Backend returns public posts
```

### ✅ Authenticated Content Access
```bash
# Logged-in user browsing personalized content
curl -H "Authorization: Bearer YOUR_JWT" \
     http://localhost:8888/api/a/timeline/feed

# Works! Backend returns personalized feed based on X-User-ID
```

### ✅ Mixed Content (Same Endpoint)
```bash
# Same endpoint works for both:

# Anonymous: See public profile
curl http://localhost:8888/api/a/users/123

# Authenticated: See full profile + private info
curl -H "Authorization: Bearer YOUR_JWT" \
     http://localhost:8888/api/a/users/123
```

### ✅ Authentication Flows (Public)
```bash
# Registration (no JWT needed)
curl -X POST http://localhost:8888/api/a/auth/register \
  -d '{"username":"john","email":"john@example.com","password":"secret"}'

# Login (no JWT needed)
curl -X POST http://localhost:8888/api/a/auth/login \
  -d '{"email":"john@example.com","password":"secret"}'
```

### ❌ Protected Resources
```bash
# Trying to access Service B without JWT
curl http://localhost:8888/api/b/admin/users

# Returns: 401 Unauthorized (JWT required)
```

---

## 🔐 Backend Implementation

### Service A - Reading Optional Headers

```go
// pkg/middleware/gateway_auth.go

package middleware

import (
	"github.com/gofiber/fiber/v2"
)

// OptionalGatewayAuth extracts user info if present
func OptionalGatewayAuth(c *fiber.Ctx) error {
	// Check if user is authenticated
	authenticated := c.Get("X-Authenticated") == "true"
	
	if authenticated {
		// Extract user info
		userID := c.Get("X-User-ID")
		username := c.Get("X-Username")
		email := c.Get("X-Email")
		role := c.Get("X-Role")
		
		// Store in context
		c.Locals("authenticated", true)
		c.Locals("user_id", userID)
		c.Locals("username", username)
		c.Locals("email", email)
		c.Locals("role", role)
	} else {
		// Anonymous user
		c.Locals("authenticated", false)
	}
	
	return c.Next()
}

// IsAuthenticated checks if request is authenticated
func IsAuthenticated(c *fiber.Ctx) bool {
	auth, ok := c.Locals("authenticated").(bool)
	return ok && auth
}

// GetUserID returns user ID or empty string
func GetUserID(c *fiber.Ctx) string {
	if !IsAuthenticated(c) {
		return ""
	}
	if userID, ok := c.Locals("user_id").(string); ok {
		return userID
	}
	return ""
}
```

### Handler Example - Public + Auth Endpoint

```go
// handlers/posts.go

func SearchPostsHandler(c *fiber.Ctx) error {
	query := c.Query("q")
	
	// Check if user is authenticated
	if middleware.IsAuthenticated(c) {
		// Authenticated: Return personalized results
		userID := middleware.GetUserID(c)
		posts := database.SearchPostsPersonalized(query, userID)
		return c.JSON(posts)
	} else {
		// Anonymous: Return public results
		posts := database.SearchPostsPublic(query)
		return c.JSON(posts)
	}
}
```

### Handler Example - Auth Required Endpoint

```go
// handlers/timeline.go

func GetTimelineFeedHandler(c *fiber.Ctx) error {
	// Require authentication
	if !middleware.IsAuthenticated(c) {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"error": "authentication_required",
			"message": "Please log in to view your timeline",
		})
	}
	
	userID := middleware.GetUserID(c)
	feed := database.GetTimelineFeed(userID)
	return c.JSON(feed)
}
```

---

## 📊 Logging Examples

### Anonymous Request
```
[JWT] No token provided (anonymous access) - Path: /api/a/posts/search
[HEADERS] No user claims available (anonymous request) - Path: /api/a/posts/search
[GATEWAY] GET /api/a/posts/search -> http://localhost:8080/posts/search 200
```

### Authenticated Request
```
[JWT] ✓ Optional token validated for user: john_doe (ID: 123) - Path: /api/a/posts/search - Duration: 15ms
[HEADERS] ✓ User headers set - User: john_doe (ID: 123, Role: admin) - Path: /api/a/posts/search
[GATEWAY] GET /api/a/posts/search -> http://localhost:8080/posts/search 200
```

### Invalid Token (Graceful Degradation)
```
[JWT] Token validation failed (anonymous access): token is expired - Path: /api/a/posts/search
[HEADERS] No user claims available (anonymous request) - Path: /api/a/posts/search
[GATEWAY] GET /api/a/posts/search -> http://localhost:8080/posts/search 200
```

### Protected Route Without Token
```
[JWT] Missing Authorization header - Path: /api/b/admin/users
[GATEWAY] Error: 401 Unauthorized
```

---

## 🎭 Comparison: Required vs Optional JWT

| Feature | JWTMiddleware | OptionalJWTMiddleware |
|---------|---------------|----------------------|
| **No token** | ❌ 401 Error | ✅ Allow (anonymous) |
| **Invalid token** | ❌ 401 Error | ✅ Allow (anonymous) |
| **Expired token** | ❌ 401 Error | ✅ Allow (anonymous) |
| **Valid token** | ✅ Inject headers | ✅ Inject headers |
| **Use case** | Admin, private data | Public + personalized |

---

## ✅ Benefits of Hybrid Mode

1. **✅ Flexibility**: Same endpoint serves both public and authenticated users
2. **✅ Better UX**: Anonymous users can browse without login
3. **✅ Personalization**: Authenticated users get customized content
4. **✅ Graceful Degradation**: Invalid tokens don't break the experience
5. **✅ Backend Control**: Backend decides per-endpoint auth requirements
6. **✅ SEO Friendly**: Public content accessible to crawlers

---

## 🚀 Testing

### Test 1: Public access to public endpoint
```bash
curl http://localhost:8888/api/a/posts/search?q=test
# ✅ Should work without token
```

### Test 2: Authenticated access to same endpoint
```bash
curl -H "Authorization: Bearer YOUR_JWT" \
     http://localhost:8888/api/a/posts/search?q=test
# ✅ Should work with personalized results
```

### Test 3: Invalid token graceful degradation
```bash
curl -H "Authorization: Bearer INVALID_TOKEN" \
     http://localhost:8888/api/a/posts/search?q=test
# ✅ Should work as anonymous
```

### Test 4: Protected endpoint without token
```bash
curl http://localhost:8888/api/b/admin/users
# ❌ Should return 401 Unauthorized
```

### Test 5: Protected endpoint with token
```bash
curl -H "Authorization: Bearer YOUR_JWT" \
     http://localhost:8888/api/b/admin/users
# ✅ Should work with user headers
```

---

## 📝 Summary

**Gateway now supports:**
- ✅ Public routes (no auth)
- ✅ Hybrid routes (optional auth - works for both)
- ✅ Protected routes (required auth)

**This enables:**
- ✅ ~60+ public endpoints from backend accessible without JWT
- ✅ Authenticated users get personalized content
- ✅ Anonymous users can browse public content
- ✅ Backend controls per-endpoint authorization logic

**Perfect for:**
- 🎯 Social media platforms
- 🎯 Content platforms with public/private content
- 🎯 E-commerce with guest checkout
- 🎯 APIs with public + premium features

**Status**: ✅ Production Ready! 🚀
