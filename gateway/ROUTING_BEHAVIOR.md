# Gateway Routing Behavior - Chi tiết

## 📋 Tóm tắt Routing Rules

### 1. `/api/a/*` - Service A Routes
**Middleware**: JWT + Headers  
**Logic**: Strip `/api/a` prefix

| Gateway Request | Forwards To Service A |
|----------------|---------------------|
| `GET /api/a/users` | `GET http://localhost:8080/users` |
| `GET /api/a/posts/123` | `GET http://localhost:8080/posts/123` |
| `POST /api/a/comments` | `POST http://localhost:8080/comments` |

**Code:**
```go
targetPath := strings.TrimPrefix(originalPath, "/api/a")
// Example: /api/a/users → /users
```

---

### 2. `/api/b/*` - Service B Routes
**Middleware**: JWT + Headers  
**Logic**: Strip `/api/b` prefix

| Gateway Request | Forwards To Service B |
|----------------|---------------------|
| `GET /api/b/products` | `GET http://localhost:8081/products` |
| `GET /api/b/orders/456` | `GET http://localhost:8081/orders/456` |
| `POST /api/b/cart` | `POST http://localhost:8081/cart` |

**Code:**
```go
targetPath := strings.TrimPrefix(originalPath, "/api/b")
// Example: /api/b/products → /products
```

---

### 3. `/social/*` - Social Routes (Service A)
**Middleware**: JWT + Headers  
**Logic**: Strip `/social` prefix

| Gateway Request | Forwards To Service A |
|----------------|---------------------|
| `GET /social/api/posts/123` | `GET http://localhost:8080/api/posts/123` ✅ |
| `GET /social/api/friends` | `GET http://localhost:8080/api/friends` |
| `POST /social/api/comments` | `POST http://localhost:8080/api/comments` |
| `GET /social/search/popular` | `GET http://localhost:8080/search/popular` |

**Code:**
```go
targetPath := strings.TrimPrefix(originalPath, "/social")
// Example: /social/api/posts/123 → /api/posts/123
// Example: /social/search/popular → /search/popular
```

**⚠️ Lưu ý:** Route này strips `/social` prefix, phần còn lại giữ nguyên!

---

### 4. `/healthz` - Health Check
**Middleware**: None (Public)  
**Logic**: Gateway response (không proxy)

| Gateway Request | Response |
|----------------|----------|
| `GET /healthz` | `{"ok": true, "service": "gateway"}` |

---

## 🔍 Chi tiết Flow cho `/social/*`

### Example 1: Social API with `/api` prefix
```
Client Request:
  GET http://localhost:8888/social/api/posts/1c5e2431-7637-42b0-9377-a813d1646125
  Authorization: Bearer <JWT>

↓ Gateway Processing:
  1. Path: /social/api/posts/1c5e2431-7637-42b0-9377-a813d1646125
  2. JWT Middleware validates token ✅
  3. Headers Middleware injects X-User-* headers
  4. Strip "/social": /api/posts/1c5e2431-7637-42b0-9377-a813d1646125
  
↓ Forward to Service A:
  GET http://localhost:8080/api/posts/1c5e2431-7637-42b0-9377-a813d1646125
  Headers: X-User-ID, X-Username, X-Email, X-Role, etc.
```

### Example 2: Social search without `/api` prefix
```
Client Request:
  GET http://localhost:8888/social/search/popular
  Authorization: Bearer <JWT>

↓ Gateway Processing:
  1. Path: /social/search/popular
  2. JWT Middleware validates token ✅
  3. Headers Middleware injects X-User-* headers
  4. Strip "/social": /search/popular
  
↓ Forward to Service A:
  GET http://localhost:8080/search/popular
  Headers: X-User-ID, X-Username, X-Email, X-Role, etc.
```

---

## 🎯 URL Patterns Summary

### Service A có 2 entry points qua gateway:

#### Via `/api/a/*`:
```
Gateway: /api/a/users
Service A: /users
```

#### Via `/social/*`:
```
Gateway: /social/api/posts/123
Service A: /api/posts/123

Gateway: /social/search/popular  
Service A: /search/popular
```

---

## 🔐 Authentication Requirements

| Route | JWT Required | User Headers Injected |
|-------|-------------|---------------------|
| `/api/a/*` | ✅ Yes | ✅ Yes |
| `/api/b/*` | ✅ Yes | ✅ Yes |
| `/social/*` | ✅ Yes | ✅ Yes |
| `/healthz` | ❌ No | ❌ No |

---

## 📝 Headers Injected to Backend

Tất cả protected routes sẽ nhận các headers sau:

```http
X-User-ID: 123
X-Username: john_doe
X-Email: john@example.com
X-Role: admin
X-Permissions: read,write,delete
X-Subject: user-subject-id
X-Token-Issuer: https://your-auth-service.com
```

---

## ✅ Routing Behavior - CONFIRMED!

Current routing behavior for `/social/*` endpoints:
- ✅ Strips `/social` prefix completely
- ✅ Preserves remaining path structure
- ✅ Works correctly with paths like `/social/api/posts/123`
- ✅ JWT authentication applied
- ✅ User headers injected

**Status**: All routing behaviors are working as expected! 🎉
