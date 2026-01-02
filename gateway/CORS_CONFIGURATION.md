# CORS Configuration Guide

## 🌐 CORS (Cross-Origin Resource Sharing) Overview

Gateway has CORS middleware enabled to allow frontend applications from different origins to access the API.

---

## ✅ Current Configuration

### Default Setup (Development)

By default, the gateway allows requests from `http://localhost:5173`:

```go
allowedOrigins := getEnv("CORS_ORIGINS", "http://localhost:5173")

app.Use(cors.New(cors.Config{
    AllowOrigins:     allowedOrigins,
    AllowHeaders:     "Origin, Content-Type, Accept, Authorization",
    AllowMethods:     "GET, POST, PUT, DELETE, PATCH, OPTIONS",
    AllowCredentials: true,
}))
```

---

## 🔧 Configuration via Environment Variable

### Single Origin

```bash
export CORS_ORIGINS="http://localhost:5173"
```

### Multiple Origins (comma-separated)

```bash
export CORS_ORIGINS="http://localhost:5173,http://localhost:3000,https://yourapp.com"
```

### Allow All Origins (Development Only - NOT for production!)

```bash
export CORS_ORIGINS="*"
```

⚠️ **Warning**: Using `*` is not secure for production. Always specify exact origins.

---

## 📋 CORS Headers Returned

When a valid cross-origin request is made, the gateway returns:

```http
Access-Control-Allow-Origin: http://localhost:5173
Access-Control-Allow-Methods: GET, POST, PUT, DELETE, PATCH, OPTIONS
Access-Control-Allow-Headers: Origin, Content-Type, Accept, Authorization
Access-Control-Allow-Credentials: true
```

---

## 🧪 Testing CORS

### Test 1: Preflight Request (OPTIONS)

```bash
curl -X OPTIONS http://localhost:8888/api/a/users \
  -H "Origin: http://localhost:5173" \
  -H "Access-Control-Request-Method: POST" \
  -H "Access-Control-Request-Headers: Authorization" \
  -v
```

Expected response headers:
```
Access-Control-Allow-Origin: http://localhost:5173
Access-Control-Allow-Methods: GET, POST, PUT, DELETE, PATCH, OPTIONS
Access-Control-Allow-Headers: Origin, Content-Type, Accept, Authorization
Access-Control-Allow-Credentials: true
```

### Test 2: Actual Request with Origin

```bash
curl http://localhost:8888/api/a/posts/search \
  -H "Origin: http://localhost:5173" \
  -v
```

Should return with `Access-Control-Allow-Origin` header.

---

## 🎯 Common Frontend Use Cases

### Fetch API

```javascript
fetch('http://localhost:8888/api/a/posts/search', {
  method: 'GET',
  credentials: 'include', // Important for cookies/auth
  headers: {
    'Content-Type': 'application/json',
    'Authorization': 'Bearer YOUR_JWT_TOKEN'
  }
})
```

### Axios

```javascript
axios.get('http://localhost:8888/api/a/posts/search', {
  withCredentials: true, // Important for cookies/auth
  headers: {
    'Authorization': 'Bearer YOUR_JWT_TOKEN'
  }
})
```

### WebSocket

```javascript
const ws = new WebSocket('ws://localhost:8888/ws/notifications');
// CORS is handled by the initial HTTP upgrade request
```

---

## 🚀 Production Configuration

### Recommended Setup for Production

```bash
# .env or environment variables
CORS_ORIGINS=https://app.yourdomain.com,https://admin.yourdomain.com
PORT=8888
SERVICE_A_URL=http://backend-service-a:8080
SERVICE_B_URL=http://backend-service-b:8081
```

### Nginx/Load Balancer Notes

If you're behind a load balancer that already handles CORS, you can disable gateway CORS by setting empty origins:

```bash
export CORS_ORIGINS=""
```

Then remove or comment out the CORS middleware in `main.go`.

---

## 🔐 Security Best Practices

### ✅ DO:
- **Specify exact origins** in production
- **Use HTTPS origins** in production (`https://yourapp.com`)
- **Enable credentials** only if needed (cookies, auth headers)
- **Review allowed methods** - only allow what's necessary

### ❌ DON'T:
- **Use `*` in production** - major security risk
- **Allow origins you don't control**
- **Expose sensitive endpoints** without proper authentication
- **Mix HTTP and HTTPS** origins

---

## 🐛 Troubleshooting

### Issue 1: "No 'Access-Control-Allow-Origin' header present"

**Cause**: CORS middleware not enabled or wrong origin configured

**Solution**:
```bash
# Check CORS_ORIGINS matches your frontend origin
echo $CORS_ORIGINS

# Should output: http://localhost:5173 (or your frontend URL)
```

### Issue 2: "The value of the 'Access-Control-Allow-Origin' header must not be the wildcard '*'"

**Cause**: Using `*` with `AllowCredentials: true`

**Solution**: Specify exact origins instead of `*`

### Issue 3: Preflight OPTIONS requests failing

**Cause**: CORS middleware not positioned before other middleware

**Solution**: Ensure CORS is added BEFORE routes and other middleware in `main.go`

```go
app := fiber.New(...)

// CORS MUST be first
app.Use(cors.New(...))

// Then other middleware
app.All("/api/a/*", middleware.OptionalJWT, ...)
```

### Issue 4: Credentials not being sent

**Cause**: Frontend not setting `credentials: 'include'` or `withCredentials: true`

**Solution**:
```javascript
// Fetch
fetch(url, { credentials: 'include' })

// Axios
axios.get(url, { withCredentials: true })
```

---

## 📊 CORS Flow Diagram

```
Browser (http://localhost:5173)
    ↓
1. Preflight Request (OPTIONS)
   Origin: http://localhost:5173
    ↓
Gateway CORS Middleware
    ├─ Check: Origin in CORS_ORIGINS? ✓
    ├─ Add: Access-Control-Allow-Origin header
    ├─ Add: Access-Control-Allow-Methods header
    ├─ Add: Access-Control-Allow-Headers header
    └─ Add: Access-Control-Allow-Credentials header
    ↓
2. Browser receives CORS headers ✓
    ↓
3. Actual Request (GET/POST/etc.)
   Origin: http://localhost:5173
   Authorization: Bearer JWT
    ↓
Gateway CORS Middleware
    └─ Add: Access-Control-Allow-Origin header
    ↓
4. Request proxied to backend ✓
```

---

## 📝 Configuration Summary

| Environment | CORS_ORIGINS | AllowCredentials | Security Level |
|-------------|--------------|------------------|----------------|
| **Development** | `http://localhost:5173` | `true` | Medium |
| **Staging** | `https://staging.yourapp.com` | `true` | High |
| **Production** | `https://yourapp.com` | `true` | High |
| **Testing** | `*` | `false` | Low (dev only!) |

---

## ✅ Verification Checklist

After configuring CORS, verify:

- [ ] Preflight OPTIONS requests return 200 OK
- [ ] `Access-Control-Allow-Origin` header present in responses
- [ ] Frontend can make GET requests
- [ ] Frontend can make POST requests with body
- [ ] Frontend can send Authorization headers
- [ ] WebSocket connections work (if applicable)
- [ ] Credentials (cookies) are sent/received (if needed)

---

## 🎉 Status

✅ **CORS Enabled and Working!**

Your frontend at `http://localhost:5173` can now make requests to the gateway at `http://localhost:8888` without CORS errors!

For production deployment, remember to update `CORS_ORIGINS` to your production frontend URL.
