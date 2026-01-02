# Debug Guide: "Invalid user ID" Error - /api/users/blocked

## 🎯 Purpose

This guide helps you debug the "Invalid user ID" error by analyzing ultra-detailed logs added to the system.

## 📋 What Was Added

### 1. Ultra-Debug Logging in GetBlockedUsers Handler
- Request details (IP, path, query, method)
- Authorization header inspection (partial for security)
- JWT token claims (userID, username, email)
- Type checking at every step
- UUID validation
- Database query results

### 2. Enhanced JWT Middleware Logging
- Token validation results
- UUID parsing success/failure
- User information extracted from token

## 🔍 How to Debug

### Step 1: Restart Backend

**CRITICAL:** The new logging code only works after restarting the backend!

```bash
# If using Docker
cd custom-backend
docker-compose down
docker-compose up --build

# If running locally
cd custom-backend
go build -o server cmd/server/main.go
./server
```

### Step 2: Make Request to /api/users/blocked

```bash
curl -v -X GET "http://localhost:8080/api/users/blocked?limit=100" \
  -H "Authorization: Bearer YOUR_TOKEN_HERE"
```

### Step 3: Check Backend Logs

Look for this pattern in logs:

```
================================================================================
🔍 [GetBlockedUsers] NEW REQUEST
🔍 IP: 127.0.0.1
🔍 Path: /api/users/blocked
🔍 Query: limit=100
🔍 Method: GET
🔍 Auth Header: Bearer eyJhbGciOi...XXXXX
🔍 Locals userID: <UUID> (type: uuid.UUID)
🔍 Locals username: user@example.com
🔍 Locals email: user@example.com
✅ [GetBlockedUsers] userID is uuid.UUID type: 12345678-1234-1234-1234-123456789abc
✅ [GetBlockedUsers] Validation passed - currentUserID: 12345678-1234-1234-1234-123456789abc
🔍 [GetBlockedUsers] Fetching blocks - limit: 100, offset: 0
✅ [GetBlockedUsers] Found 0 blocks
✅ [GetBlockedUsers] Total blocked users: 0
✅ [GetBlockedUsers] SUCCESS - Returning 0 users
================================================================================
```

## 🚨 Error Scenarios & Solutions

### Scenario 1: Auth Header Missing

**Log Pattern:**
```
🔍 Auth Header: MISSING
```

**Cause:** No Authorization header sent

**Solution:** Check frontend code - ensure Bearer token is included

**Frontend Fix:**
```typescript
const response = await fetch('/api/users/blocked', {
  headers: {
    'Authorization': `Bearer ${token}`
  }
});
```

---

### Scenario 2: userID is NOT uuid.UUID type

**Log Pattern:**
```
❌ [GetBlockedUsers] userID is NOT uuid.UUID type
🔄 [GetBlockedUsers] Attempting to parse userID from string: ...
```

**Cause:** JWT middleware stored userID as string instead of UUID

**Solution:** Check which token type is being used (HS256 vs RS256)

---

### Scenario 3: userID is uuid.Nil (Empty UUID)

**Log Pattern:**
```
✅ [GetBlockedUsers] userID is uuid.UUID type: 00000000-0000-0000-0000-000000000000
❌ [GetBlockedUsers] userID is uuid.Nil (empty UUID)
```

**Response:**
```json
{
  "error": "Invalid or missing user ID",
  "debug": {
    "reason": "UUID is nil/empty"
  }
}
```

**Cause:** JWT middleware parsed an invalid user_id from token

**Check:**
1. Decode your JWT token at https://jwt.io
2. Look at the `user_id` claim
3. Verify it's a valid UUID format

**Solution:** Token needs to be regenerated with valid user_id

---

### Scenario 4: Failed to Parse UUID from String

**Log Pattern:**
```
❌ [GetBlockedUsers] userID is also NOT string type - returning 400
```

**Response:**
```json
{
  "error": "Invalid user ID format",
  "debug": {
    "received_type": "<nil>",
    "received_value": null
  }
}
```

**Cause:** JWT middleware didn't set userID in context at all

**Check Middleware Logs:**
```
❌ [JWTMiddleware] Invalid user_id in RS256 token: <empty> (error: ...)
```

**Solution:** Token is malformed or expired - user needs to re-login

---

### Scenario 5: Middleware Rejects Token Before Handler

**Log Pattern:**
```
(No GetBlockedUsers logs appear)
```

**Response:**
```json
{
  "error": "Invalid user ID in token"
}
```

**HTTP Status:** 401 Unauthorized

**Cause:** JWT middleware rejected the token before reaching handler

**Check Middleware Logs:**
```
❌ [JWTMiddleware] Invalid user_id in RS256 token: (empty string) (error: invalid UUID length: 0)
```

**Solution:** 
1. User needs to logout and login again
2. Clear browser cookies/localStorage
3. Regenerate token with valid UUID

---

## 🧪 Testing Commands

### Test 1: Check Your Current Token

```bash
# Get your token from browser localStorage or cookie
TOKEN="your_token_here"

# Decode token (without verification)
echo $TOKEN | cut -d'.' -f2 | base64 -d 2>/dev/null | jq .
```

Look for `user_id` field:
```json
{
  "user_id": "12345678-1234-1234-1234-123456789abc",  // ✅ Valid
  "email": "user@example.com",
  "exp": 1234567890
}
```

---

### Test 2: Test Endpoint with Logging

```bash
# Terminal 1: Watch backend logs
docker logs -f backend-container-name

# Terminal 2: Make request
curl -v -X GET "http://localhost:8080/api/users/blocked?limit=100" \
  -H "Authorization: Bearer $TOKEN" \
  2>&1 | tee request.log
```

---

### Test 3: Test Token Validity

```bash
# Test if token is accepted by any protected endpoint
curl -X GET "http://localhost:8080/api/users/me" \
  -H "Authorization: Bearer $TOKEN"
```

If `/api/users/me` works but `/api/users/blocked` doesn't → problem is specific to handler
If `/api/users/me` fails → problem is in token itself

---

## 📊 Log Analysis Checklist

When debugging, check these in order:

- [ ] **Backend restarted** after code changes
- [ ] **Authorization header present** in request
- [ ] **Token format correct** (starts with "Bearer ")
- [ ] **userID appears in Locals** (not nil)
- [ ] **userID has correct type** (uuid.UUID or string)
- [ ] **userID is not empty UUID** (not 00000000-0000-0000-0000-000000000000)
- [ ] **Database query succeeds** (no DB errors)

---

## 🔧 Quick Fixes

### Fix 1: Force User Re-login

```typescript
// Frontend - Force logout and clear everything
localStorage.clear();
sessionStorage.clear();
document.cookie.split(";").forEach(c => {
  document.cookie = c.trim().split("=")[0] + "=;expires=Thu, 01 Jan 1970 00:00:00 UTC;path=/";
});
window.location.href = '/login';
```

### Fix 2: Verify Token Generation

Check your login/auth endpoint to ensure it generates proper tokens:

```go
// Ensure user_id is included in token
claims := jwt.MapClaims{
    "user_id": user.ID.String(), // ← Must be valid UUID string
    "email": user.Email,
    "exp": time.Now().Add(time.Hour * 24).Unix(),
}
```

### Fix 3: Check Database User ID

```sql
-- Verify user has valid UUID
SELECT id, email, username 
FROM users 
WHERE email = 'your.email@example.com';

-- Should return:
-- id: 12345678-1234-1234-1234-123456789abc (valid UUID format)
```

---

## 📱 Frontend Debugging

Add console logging to see what's being sent:

```typescript
// Before making request
console.log('🔍 Token:', token?.substring(0, 20) + '...');
console.log('🔍 Headers:', {
  'Authorization': `Bearer ${token?.substring(0, 20)}...`
});

// After response
console.log('🔍 Response:', response.status, await response.json());
```

---

## 🎯 Expected Success Flow

```
1. Frontend sends request with Bearer token
   ↓
2. Middleware extracts token
   ✅ [JWTMiddleware] RS256 token validated - userID: xxx, email: xxx
   ↓
3. Middleware sets c.Locals("userID", uuid.UUID)
   ↓
4. Handler receives request
   ✅ [GetBlockedUsers] userID is uuid.UUID type: xxx
   ↓
5. Validation passes
   ✅ [GetBlockedUsers] Validation passed - currentUserID: xxx
   ↓
6. Database query executes
   ✅ [GetBlockedUsers] Found X blocks
   ↓
7. Success response
   ✅ [GetBlockedUsers] SUCCESS - Returning X users
```

---

## ⚠️ Common Mistakes

### 1. Not Restarting Backend
**Problem:** Old code still running
**Solution:** Always restart after code changes

### 2. Using Expired Token
**Problem:** Token is valid but expired
**Solution:** Check `exp` claim in token, re-login if expired

### 3. OAuth vs Regular Login Token Mismatch
**Problem:** Different token formats
**Solution:** Check which login method was used

### 4. Browser Cache
**Problem:** Old token cached
**Solution:** Hard refresh (Ctrl+Shift+R) or clear cache

---

## 📞 Still Stuck?

If logs show success but frontend still gets error:

1. **Check network tab** - Is response actually successful?
2. **Check for middleware** - Is another middleware rejecting it?
3. **Check proxy/nginx** - Is reverse proxy modifying headers?
4. **Check CORS** - Are CORS errors being hidden?

**Share these logs for help:**
- Backend logs (from request start to end)
- Network tab screenshot
- Token payload (decode at jwt.io, hide sensitive data)
- Request headers from network tab

---

## ✅ Success Criteria

You've fixed it when you see:

**Backend Logs:**
```
✅ [GetBlockedUsers] SUCCESS - Returning X users
```

**Frontend Response:**
```json
{
  "users": [],
  "total": 0,
  "limit": 100,
  "offset": 0
}
```

**HTTP Status:** 200 OK

---

## 📅 Created

December 18, 2025

## 🔄 Version

1.0 - Ultra Debug Version with comprehensive logging
