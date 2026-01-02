# JWT Gateway - Quick Start Guide

## 🚀 Start Gateway với JWT Authentication

```bash
# Navigate to gateway directory
cd /Users/work2/Documents/Microservices/gateway

# Run gateway (JWKS will connect to Service A)
go run cmd/server/main.go
```

## ✅ Expected Startup Logs

```
[GATEWAY] Initializing JWT authentication...
[JWT] Initializing JWKS client with URL: http://localhost:8080/.well-known/jwks.json
[JWT] JWKS client initialized successfully
[GATEWAY] Starting server on port 8888
[GATEWAY] SERVICE_A_URL=http://localhost:8080
[GATEWAY] SERVICE_B_URL=http://localhost:8081
[GATEWAY] JWT Authentication: HYBRID MODE
[GATEWAY] - Optional JWT (public + auth): /api/a/*, /social/*
[GATEWAY] - Required JWT (protected): /api/b/*
[GATEWAY] - Public (no JWT): /healthz
```

## 🧪 Quick Tests

### 1. Test Public Route (No JWT needed)
```bash
curl http://localhost:8888/healthz
# ✅ Should return: {"ok":true,"service":"gateway"}
```

### 2. Test Optional JWT Route WITHOUT JWT (Anonymous Access)
```bash
curl http://localhost:8888/api/a/posts/search
# ✅ Should work! Returns public content (no user headers sent to backend)
```

### 3. Test Optional JWT Route WITH JWT (Authenticated Access)
```bash
# Get a JWT token from your auth service first, then:
curl -H "Authorization: Bearer YOUR_JWT_TOKEN" \
     http://localhost:8888/api/a/posts/search
# ✅ Should work! Returns personalized content (with user headers sent to backend)
```

### 4. Test Protected Route WITHOUT JWT
```bash
curl http://localhost:8888/api/b/admin/users
# ❌ Should return 401: {"error":"unauthorized","message":"Missing authorization token"}
```

## 📋 Architecture Flow

```
Client Request
    ↓
    Authorization: Bearer <JWT_TOKEN>
    ↓
[Gateway :8888]
    ↓
[JWT Middleware]
    ├─ Extract token from Authorization header
    ├─ Verify RS256 signature via JWKS
    ├─ Validate claims (iss, aud, exp)
    └─ Extract user info (user_id, username, email, role)
    ↓
[Headers Middleware]
    ├─ Set X-User-ID
    ├─ Set X-Username
    ├─ Set X-Email
    ├─ Set X-Role
    └─ Set X-Permissions
    ↓
[Proxy to Backend Service]
    ↓
Backend receives request with user headers!
```

## 🔑 Headers Injected to Backend

When JWT is valid, gateway injects these headers:

```
X-User-ID: 123
X-Username: john_doe
X-Email: john@example.com
X-Role: admin
X-Permissions: read,write,delete
```

## 🎯 Routes Summary

| Route | Auth Mode | Forwards To |
|-------|-----------|-------------|
| `GET /healthz` | 🟢 Public | Gateway health check |
| `/api/a/*` | 🟡 Optional | Service A (port 8080) - Works with or without JWT |
| `/social/*` | 🟡 Optional | Service A (port 8080) - Works with or without JWT |
| `/api/b/*` | 🔴 Required | Service B (port 8081) - Must have JWT |

**Legend:**
- 🟢 Public: No JWT needed
- 🟡 Optional: Works for both anonymous and authenticated users
- 🔴 Required: JWT must be present and valid

## ⚙️ Environment Variables

```bash
# Required (with defaults)
export PORT="8888"
export SERVICE_A_URL="http://localhost:8080"
export SERVICE_B_URL="http://localhost:8081"
export JWKS_URL="http://localhost:8080/.well-known/jwks.json"

# Optional JWT validation
export JWT_ISSUER="https://your-auth-service.com"
export JWT_AUDIENCE="your-api-audience"
```

## 📚 Full Documentation

- **JWT Setup Guide**: [GATEWAY_JWT_AUTHENTICATION_GOLANG.md](./GATEWAY_JWT_AUTHENTICATION_GOLANG.md)
- **Hybrid Mode Guide**: [OPTIONAL_JWT_GUIDE.md](./OPTIONAL_JWT_GUIDE.md)
- **Gateway Info**: [README.md](./README.md)

## 🔧 Next Steps for Backend Services

Backend services need to read the injected headers:

```go
// In your backend service (Service A or B)
func handler(c *fiber.Ctx) error {
    userID := c.Get("X-User-ID")
    username := c.Get("X-Username")
    email := c.Get("X-Email")
    role := c.Get("X-Role")
    
    // Use user info in your business logic
    // No need to verify JWT - gateway already did it!
    
    log.Printf("Request from: %s (ID: %s)", username, userID)
    
    return c.JSON(fiber.Map{
        "message": "Success",
        "user": username,
    })
}
```

See [GATEWAY_JWT_AUTHENTICATION_GOLANG.md](./GATEWAY_JWT_AUTHENTICATION_GOLANG.md) Section F for complete backend middleware examples.

## 🐛 Troubleshooting

**Problem**: `Failed to initialize JWKS`  
**Solution**: Ensure Service A is running and JWKS endpoint is accessible at `http://localhost:8080/.well-known/jwks.json`

**Problem**: `Token validation failed`  
**Solution**: Check that token is signed with correct RSA key and not expired

**Problem**: Backend không nhận headers  
**Solution**: Verify middleware order in gateway: JWT → Headers → Proxy

---

**Status**: ✅ JWT Authentication HYBRID MODE - Public + Auth Access Ready! 🚀

**Key Features:**
- 🟡 `/api/a/*` and `/social/*` work WITHOUT JWT (public access)
- 🔐 Same routes work WITH JWT (personalized/authenticated access)
- 🔴 `/api/b/*` requires JWT (fully protected)
