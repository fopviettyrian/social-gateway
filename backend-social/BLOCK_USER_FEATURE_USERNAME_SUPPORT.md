# Block User Feature - Username Support Enhancement

## ✅ Enhancement Complete

The BlockUser and UnblockUser endpoints have been enhanced to accept **both UUID and username** formats (with or without `@` prefix), matching the behavior of the FollowUser endpoint.

## Changes Made

### File: `/custom-backend/internal/api/postmenu.go`

1. **Added `strings` import** for username parsing
2. **Updated `BlockUser` function** to accept UUID or username:
   ```go
   // Try parse as UUID first
   if parsedUUID, err := uuid.Parse(id); err == nil {
       // It's a UUID - look up user by ID
       targetUserID = parsedUUID
   } else {
       // Not a UUID - treat as username (remove @ if present)
       username := strings.TrimPrefix(id, "@")
       // Look up user by username
   }
   ```

3. **Updated `UnblockUser` function** with the same pattern

## API Endpoints - All Formats Supported

### 1. Block User
```bash
# All three formats now work:
POST /api/users/{uuid}/block
POST /api/users/@username/block
POST /api/users/username/block
```

### 2. Unblock User
```bash
# All three formats now work:
DELETE /api/users/{uuid}/block
DELETE /api/users/@username/block
DELETE /api/users/username/block
```

### 3. Get Blocked Users (unchanged)
```bash
GET /api/users/blocked?limit=20&offset=0
```

## Test Examples

### Prerequisites
```bash
# 1. Start the backend server
cd /Users/work2/Documents/X-18\ mảcetplase/custom-backend
./server

# 2. Get your auth token (replace with your login credentials)
TOKEN=$(curl -s -X POST http://localhost:8080/api/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"your@email.com","password":"yourpassword"}' | jq -r '.token')
```

### Test 1: Block by Username (with @)
```bash
curl -X POST http://localhost:8080/api/users/@testuser/block \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json"

# Expected Response:
# {"success":true,"blockerId":"xxx-xxx-xxx","blockedId":"yyy-yyy-yyy"}
```

### Test 2: Block by Username (without @)
```bash
curl -X POST http://localhost:8080/api/users/testuser/block \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json"

# Expected Response:
# {"success":true,"blockerId":"xxx-xxx-xxx","blockedId":"yyy-yyy-yyy","message":"User already blocked"}
```

### Test 3: Block by UUID
```bash
# Get user UUID first
USER_ID=$(curl -s http://localhost:8080/api/users/username/testuser | jq -r '.id')

curl -X POST http://localhost:8080/api/users/$USER_ID/block \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json"

# Expected Response:
# {"success":true,"blockerId":"xxx-xxx-xxx","blockedId":"yyy-yyy-yyy","message":"User already blocked"}
```

### Test 4: Unblock by Username (with @)
```bash
curl -X DELETE http://localhost:8080/api/users/@testuser/block \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json"

# Expected Response:
# {"success":true,"message":"User unblocked successfully"}
```

### Test 5: Unblock by Username (without @)
```bash
curl -X DELETE http://localhost:8080/api/users/testuser/block \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json"

# Expected Response (if already unblocked):
# {"error":"Block not found"}
```

### Test 6: Unblock by UUID
```bash
curl -X DELETE http://localhost:8080/api/users/$USER_ID/block \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json"

# Expected Response (if already unblocked):
# {"error":"Block not found"}
```

### Test 7: Invalid Username
```bash
curl -X POST http://localhost:8080/api/users/@nonexistentuser999/block \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json"

# Expected Response:
# {"error":"User not found"}
```

### Test 8: Block Yourself (should fail)
```bash
# Try to block your own username
curl -X POST http://localhost:8080/api/users/@yourusername/block \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json"

# Expected Response:
# {"error":"Cannot block yourself"}
```

### Test 9: Get Blocked Users List
```bash
curl -X GET "http://localhost:8080/api/users/blocked?limit=10&offset=0" \
  -H "Authorization: Bearer $TOKEN"

# Expected Response:
# {
#   "users": [
#     {
#       "id": "xxx-xxx-xxx",
#       "username": "testuser",
#       "display_name": "Test User",
#       "avatar_url": "...",
#       ...
#     }
#   ],
#   "total": 1,
#   "limit": 10,
#   "offset": 0
# }
```

## Complete Test Scenario

```bash
#!/bin/bash
# Complete test scenario for block feature with username support

# Setup
TOKEN="your-jwt-token-here"
TARGET_USERNAME="testuser"
BASE_URL="http://localhost:8080"

echo "=== Test 1: Block user by username with @ ==="
curl -X POST "$BASE_URL/api/users/@$TARGET_USERNAME/block" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json"
echo -e "\n"

sleep 1

echo "=== Test 2: Verify user is blocked (list) ==="
curl -X GET "$BASE_URL/api/users/blocked" \
  -H "Authorization: Bearer $TOKEN"
echo -e "\n"

sleep 1

echo "=== Test 3: Try to block again (idempotent) ==="
curl -X POST "$BASE_URL/api/users/$TARGET_USERNAME/block" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json"
echo -e "\n"

sleep 1

echo "=== Test 4: Verify feed doesn't show blocked user's posts ==="
curl -X GET "$BASE_URL/api/timeline/home?limit=20" \
  -H "Authorization: Bearer $TOKEN" | jq '.posts[] | {username: .user.username, content: .content}'
echo -e "\n"

sleep 1

echo "=== Test 5: Unblock user by username ==="
curl -X DELETE "$BASE_URL/api/users/@$TARGET_USERNAME/block" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json"
echo -e "\n"

sleep 1

echo "=== Test 6: Verify user is unblocked (list should be empty) ==="
curl -X GET "$BASE_URL/api/users/blocked" \
  -H "Authorization: Bearer $TOKEN"
echo -e "\n"

echo "=== All tests complete! ==="
```

## Error Handling

| Scenario | HTTP Status | Response |
|----------|-------------|----------|
| User not found (UUID or username) | 404 | `{"error":"User not found"}` |
| Try to block yourself | 400 | `{"error":"Cannot block yourself"}` |
| Unauthorized (no token) | 401 | `{"error":"Unauthorized"}` |
| Already blocked (idempotent) | 200 | `{"success":true,"message":"User already blocked"}` |
| Unblock non-existent block | 404 | `{"error":"Block not found"}` |
| Database error | 500 | `{"error":"Failed to block/unblock user"}` |

## Implementation Benefits

1. **✅ User-Friendly**: Frontend can use `@username` directly from UI
2. **✅ Flexible**: Supports UUID, `@username`, and `username` formats
3. **✅ Consistent**: Matches FollowUser endpoint pattern
4. **✅ Backward Compatible**: Existing UUID-based calls still work
5. **✅ Idempotent**: Blocking same user multiple times returns success
6. **✅ Bidirectional**: Block filtering works in both directions

## Next Steps

1. ✅ Build verification passed
2. ✅ Username support implemented
3. 🔄 Test with curl commands above
4. 🔄 Deploy to production
5. 🔄 Update frontend to use username format

## Related Files

- `/custom-backend/internal/api/postmenu.go` - Block/Unblock handlers
- `/custom-backend/internal/api/timeline.go` - Feed filtering
- `/custom-backend/internal/api/posts.go` - Comment filtering
- `/custom-backend/internal/models/relations.go` - UserBlock model
- `/custom-backend/migrations/054_create_user_blocks.sql` - Database schema
- `/custom-backend/BLOCK_USER_FEATURE_TEST.md` - Original test guide (UUID only)

---

**Status**: ✅ Enhancement Complete - Ready for Testing
**Date**: December 18, 2025
