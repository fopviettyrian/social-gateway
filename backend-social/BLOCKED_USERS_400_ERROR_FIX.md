# Fix: 400 Bad Request "Invalid user ID" - /api/users/blocked

## 🐛 Problem Description

**Endpoint:** `GET /api/users/blocked?limit=100`  
**Error:** 400 Bad Request - `{error: "Invalid user ID"}`

## 🔍 Root Cause Analysis

The error occurred in the JWT middleware when processing OAuth tokens (RS256). The code was silently ignoring UUID parsing errors:

```go
// BEFORE (BROKEN):
userID, _ := uuid.Parse(customClaims.UserID)  // ← Error ignored with _
c.Locals("userID", userID)
```

### What Happened:

1. **OAuth token** with invalid/empty `user_id` field was processed
2. `uuid.Parse()` failed but error was **ignored** (`_`)
3. `uuid.Nil` (empty UUID: `00000000-0000-0000-0000-000000000000`) was stored in context
4. Handler received empty UUID and rejected it with "Invalid user ID"

### Impact:

- **Affected endpoints:** All protected endpoints using `JWTMiddleware` or `OptionalJWTMiddleware`
- **Affected users:** Users with malformed OAuth tokens, expired tokens, or tokens from incompatible providers
- **Error type:** 400 Bad Request instead of proper 401 Unauthorized

## ✅ Solution Implemented

### 1. Fixed JWT Middleware (`pkg/middleware/auth.go`)

**Changes in `JWTMiddleware` (RS256 path):**

```go
// AFTER (FIXED):
userID, err := uuid.Parse(customClaims.UserID)
if err != nil {
    log.Printf("❌ [JWTMiddleware] Invalid user_id in RS256 token: %s (error: %v)", customClaims.UserID, err)
    c.Set("WWW-Authenticate", `Bearer realm="api", error="invalid_token"`)
    return c.Status(401).JSON(fiber.Map{
        "error": "Invalid user ID in token",
    })
}

sessionID, err := uuid.Parse(customClaims.ID)
if err != nil {
    log.Printf("⚠️  [JWTMiddleware] Invalid session_id in RS256 token: %s (error: %v)", customClaims.ID, err)
    sessionID = uuid.Nil // Session ID is less critical
}

log.Printf("✅ [JWTMiddleware] RS256 token validated - userID: %s, email: %s", userID, customClaims.Email)
```

**Changes in `OptionalJWTMiddleware` (RS256 path):**

```go
userID, err := uuid.Parse(customClaims.UserID)
if err != nil {
    log.Printf("⚠️  [OptionalJWTMiddleware] Invalid user_id in RS256 token: %s (error: %v)", customClaims.UserID, err)
    // For optional middleware, skip setting userID and continue
    return c.Next()
}
```

### 2. Added Defensive Validation in Handler (`internal/api/postmenu.go`)

Added UUID nil check in `GetBlockedUsers`:

```go
// Additional validation: ensure userID is not nil/empty UUID
if currentUserID == uuid.Nil {
    return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
        "error": "Invalid or missing user ID",
    })
}
```

## 🎯 Benefits

### Security Improvements:
- ✅ Proper error handling for malformed tokens
- ✅ Returns correct HTTP status (401 instead of 400)
- ✅ Prevents empty UUIDs from reaching business logic
- ✅ Clear logging for debugging token issues

### User Experience:
- ✅ More informative error messages
- ✅ Proper WWW-Authenticate header for OAuth clients
- ✅ Distinguishes between missing token vs invalid token

### Debugging:
- ✅ Detailed logs showing exact token validation failures
- ✅ Helps identify issues with OAuth token generation
- ✅ Easier to track which provider/user has problematic tokens

## 📊 Error Response Changes

### Before (400 Bad Request):
```json
{
  "error": "Invalid user ID"
}
```

### After (401 Unauthorized):
```json
{
  "error": "Invalid user ID in token"
}
```

**Headers:** Now includes `WWW-Authenticate: Bearer realm="api", error="invalid_token"`

## 🧪 Testing

### Test Case 1: Valid OAuth Token
```bash
curl -X GET "http://localhost:8080/api/users/blocked?limit=100" \
  -H "Authorization: Bearer <valid_oauth_token>"
```
**Expected:** 200 OK with list of blocked users

### Test Case 2: Malformed OAuth Token (Empty user_id)
```bash
curl -X GET "http://localhost:8080/api/users/blocked?limit=100" \
  -H "Authorization: Bearer <token_with_empty_user_id>"
```
**Expected:** 401 Unauthorized - "Invalid user ID in token"

### Test Case 3: Regular Login Token
```bash
curl -X GET "http://localhost:8080/api/users/blocked?limit=100" \
  -H "Authorization: Bearer <regular_hs256_token>"
```
**Expected:** 200 OK (unchanged behavior)

### Test Case 4: Missing Token
```bash
curl -X GET "http://localhost:8080/api/users/blocked?limit=100"
```
**Expected:** 401 Unauthorized - "Missing authorization token"

## 📝 Related Files Modified

1. **`pkg/middleware/auth.go`**
   - Fixed `JWTMiddleware` RS256 token handling
   - Fixed `OptionalJWTMiddleware` RS256 token handling
   - Added comprehensive logging

2. **`internal/api/postmenu.go`**
   - Added UUID nil validation in `GetBlockedUsers`
   - Improved error message clarity

## 🚀 Deployment Notes

### No Database Changes Required
This is a pure code fix with no schema changes.

### Backwards Compatible
- Existing valid tokens continue to work
- Only rejects tokens that were previously causing 400 errors

### Monitoring Recommendations

After deployment, monitor logs for:
```
❌ [JWTMiddleware] Invalid user_id in RS256 token
⚠️  [JWTMiddleware] Invalid session_id in RS256 token
⚠️  [OptionalJWTMiddleware] Invalid user_id in RS256 token
```

If these appear frequently, investigate:
1. OAuth token generation logic
2. Token refresh mechanism
3. Provider-specific token format issues

## 🔗 Related Issues

- **JWT Token Format:** Ensure OAuth providers return valid UUID in `user_id` claim
- **Token Generation:** Verify token generation uses correct UUID format
- **Token Refresh:** Check refresh token logic preserves UUID format

## ✅ Status

- [x] Root cause identified
- [x] Fix implemented in middleware
- [x] Defensive validation added in handler
- [x] Logging enhanced for debugging
- [x] Documentation created
- [ ] Ready for testing
- [ ] Ready for deployment

## 📅 Date Fixed

December 18, 2025

## 👤 Fixed By

Cline AI Assistant
