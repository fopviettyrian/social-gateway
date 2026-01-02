# Gateway Service

A lightweight reverse proxy gateway built with Golang and Fiber framework. Routes requests to backend microservices with JWT authentication.

> 🔐 **NEW**: JWT Authentication with **Hybrid Mode** implemented!  
> - See [GATEWAY_JWT_AUTHENTICATION_GOLANG.md](./GATEWAY_JWT_AUTHENTICATION_GOLANG.md) for JWT setup  
> - See [OPTIONAL_JWT_GUIDE.md](./OPTIONAL_JWT_GUIDE.md) for Hybrid Mode guide  
> - See [CORS_CONFIGURATION.md](./CORS_CONFIGURATION.md) for CORS setup

## Architecture

- **Gateway**: Runs on port 8888 (default)
- **Service A**: Backend on http://localhost:8080
- **Service B**: Backend on http://localhost:8081

## Routes

| Route | Auth Mode | Action | Description |
|-------|-----------|--------|-------------|
| `GET /healthz` | 🟢 Public | Gateway health | Returns `{"ok": true, "service": "gateway"}` |
| `/api/a/*` | 🟡 Optional | Proxy to Service A | **Hybrid**: Works with or without JWT. Strips `/api/a` prefix. Injects user headers if authenticated |
| `/social/*` | 🟡 Optional | Proxy to Service A | **Hybrid**: Works with or without JWT. Strips `/social` prefix. Injects user headers if authenticated |
| `/api/b/*` | 🔴 Required | Proxy to Service B | **Protected**: Requires JWT. Strips `/api/b` prefix and forwards with user headers |

### Authentication Modes

- 🟢 **Public**: No JWT required, no headers injected
- 🟡 **Optional (Hybrid)**: Works for both anonymous and authenticated users
  - With valid JWT → Injects user headers
  - Without JWT → Allows anonymous access
- 🔴 **Required**: Must have valid JWT token to proceed

### User Headers Injected (for authenticated requests)
When JWT authentication succeeds (Optional or Required routes), the gateway injects these headers before proxying:
- `X-User-ID` - User's unique identifier
- `X-Username` - User's username
- `X-Email` - User's email address
- `X-Role` - User's role (admin, user, etc.)
- `X-Permissions` - Comma-separated list of permissions
- `X-Authenticated` - Set to "true" when user is authenticated

**Note**: On Optional routes, anonymous requests do NOT receive these headers.

## Prerequisites

- Go 1.22 or higher
- Backend services running on ports 8081 and 8082

## Installation

```bash
cd gateway
go mod download
```

## Configuration

Environment variables (all optional with defaults):

### Basic Configuration
- `PORT` - Gateway listen port (default: `8888`)
- `SERVICE_A_URL` - Service A upstream URL (default: `http://localhost:8080`)
- `SERVICE_B_URL` - Service B upstream URL (default: `http://localhost:8081`)

### JWT Configuration
- `JWKS_URL` - JWKS endpoint for JWT verification (default: `http://localhost:8080/.well-known/jwks.json`)
- `JWT_ISSUER` - Expected JWT issuer (optional)
- `JWT_AUDIENCE` - Expected JWT audience (optional)

### CORS Configuration
- `CORS_ORIGINS` - Allowed origins for CORS (default: `http://localhost:5173`)
  - Single origin: `http://localhost:5173`
  - Multiple origins: `http://localhost:5173,http://localhost:3000`

## Running

### Default configuration
```bash
cd gateway
go run ./cmd/server
```

### Custom configuration
```bash
PORT=8888 SERVICE_A_URL=http://localhost:8080 SERVICE_B_URL=http://localhost:8081 go run ./cmd/server
```

## Testing

### 1. Test Gateway Health
```bash
curl -i http://localhost:8888/healthz
```

Expected output:
```
HTTP/1.1 200 OK
Content-Type: application/json
...

{"ok":true,"service":"gateway"}
```

### 2. Test Service A Proxy
```bash
curl -i http://localhost:8888/api/a/healthz
```

Expected (if service-a is running):
```
HTTP/1.1 200 OK
...
(Response from service-a)
```

### 3. Test Service B Proxy
```bash
curl -i http://localhost:8888/api/b/healthz
```

Expected (if service-b is running):
```
HTTP/1.1 200 OK
...
(Response from service-b)
```

### 4. Test Social API Proxy (Service A)
```bash
curl -i http://localhost:8888/api/social/search/popular
```

Expected (forwards to http://localhost:8080/search/popular):
```
HTTP/1.1 200 OK
...
(Response from service-a)
```

## Troubleshooting

### Backend Connection Errors

If you see errors like:
```
Upstream error: dial tcp [::1]:8080: connect: connection refused
```

This means the backend service is not running. You need to:

1. Start service-a on port 8080
2. Start service-b on port 8081
3. Then test the gateway proxy routes again

### Port Already in Use

If port 8888 is already in use:
```bash
PORT=8889 go run ./cmd/server
```

## Features

- **Hybrid JWT Authentication** - Optional and required auth modes
- **CORS Support** - Configurable cross-origin resource sharing
- **Reverse Proxy** - Forwards HTTP method, path, query strings, headers, and body
- **Header Injection** - Automatically injects user info headers for authenticated requests
- **Response Preservation** - Maintains status codes and headers from backend
- **Request Logging** - Comprehensive logging for debugging
- **Graceful Shutdown** - Clean shutdown with JWKS cleanup

## Logs

The gateway logs all requests to stdout:
```
[GATEWAY] Starting server on port 8888
[GATEWAY] SERVICE_A_URL=http://localhost:8080
[GATEWAY] SERVICE_B_URL=http://localhost:8081
[GATEWAY] GET /healthz -> 200 OK
[GATEWAY] GET /api/a/healthz -> http://localhost:8080/healthz 200
```
