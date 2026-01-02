#!/bin/bash

# Test Script for /api/users/blocked Endpoint
# This script helps diagnose the "Invalid user ID" error

echo "========================================================================"
echo "🔍 Testing /api/users/blocked Endpoint"
echo "========================================================================"
echo ""

# Configuration
BACKEND_URL="${BACKEND_URL:-http://localhost:8080}"
TOKEN="${1:-}"

# Colors
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

# Function to print colored output
print_status() {
    local color=$1
    local message=$2
    echo -e "${color}${message}${NC}"
}

# Check if token provided
if [ -z "$TOKEN" ]; then
    print_status "$RED" "❌ ERROR: No token provided"
    echo ""
    echo "Usage:"
    echo "  $0 YOUR_ACCESS_TOKEN"
    echo ""
    echo "To get your token:"
    echo "  1. Open your browser DevTools (F12)"
    echo "  2. Go to Console tab"
    echo "  3. Run: sessionStorage.getItem('custom_access_token')"
    echo "  4. Copy the token value"
    echo ""
    exit 1
fi

echo "📋 Configuration:"
echo "  Backend URL: $BACKEND_URL"
echo "  Token (first 20 chars): ${TOKEN:0:20}..."
echo ""

# Step 1: Check backend health
print_status "$BLUE" "Step 1: Checking backend health..."
HEALTH_RESPONSE=$(curl -s -w "\n%{http_code}" "$BACKEND_URL/health" 2>&1)
HEALTH_CODE=$(echo "$HEALTH_RESPONSE" | tail -n1)

if [ "$HEALTH_CODE" = "200" ]; then
    print_status "$GREEN" "✅ Backend is running"
else
    print_status "$RED" "❌ Backend health check failed (HTTP $HEALTH_CODE)"
    print_status "$YELLOW" "⚠️  Make sure backend is running and accessible"
    exit 1
fi
echo ""

# Step 2: Decode token to check user_id
print_status "$BLUE" "Step 2: Decoding token payload..."
TOKEN_PAYLOAD=$(echo "$TOKEN" | cut -d'.' -f2)
# Add padding if needed
case $((${#TOKEN_PAYLOAD} % 4)) in
    2) TOKEN_PAYLOAD="${TOKEN_PAYLOAD}==" ;;
    3) TOKEN_PAYLOAD="${TOKEN_PAYLOAD}=" ;;
esac

DECODED=$(echo "$TOKEN_PAYLOAD" | base64 -d 2>/dev/null)
if [ $? -eq 0 ]; then
    echo "$DECODED" | jq '.' 2>/dev/null || echo "$DECODED"
    
    # Extract user_id
    USER_ID=$(echo "$DECODED" | jq -r '.user_id // .UserID // .userId // empty' 2>/dev/null)
    
    if [ -z "$USER_ID" ]; then
        print_status "$RED" "❌ No user_id found in token!"
        print_status "$YELLOW" "⚠️  Token is missing user_id claim"
        exit 1
    elif [ "$USER_ID" = "null" ]; then
        print_status "$RED" "❌ user_id is null in token!"
        exit 1
    else
        print_status "$GREEN" "✅ user_id found: $USER_ID"
        
        # Validate UUID format
        if [[ $USER_ID =~ ^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$ ]]; then
            print_status "$GREEN" "✅ user_id is valid UUID format"
        else
            print_status "$RED" "❌ user_id is NOT valid UUID format!"
            print_status "$YELLOW" "⚠️  Expected: xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
            print_status "$YELLOW" "⚠️  Got: $USER_ID"
            exit 1
        fi
    fi
else
    print_status "$RED" "❌ Failed to decode token"
    exit 1
fi
echo ""

# Step 3: Test /api/users/me endpoint
print_status "$BLUE" "Step 3: Testing /api/users/me (verify token works)..."
ME_RESPONSE=$(curl -s -w "\n%{http_code}" \
    -H "Authorization: Bearer $TOKEN" \
    "$BACKEND_URL/api/users/me" 2>&1)
ME_CODE=$(echo "$ME_RESPONSE" | tail -n1)
ME_BODY=$(echo "$ME_RESPONSE" | sed '$d')

if [ "$ME_CODE" = "200" ]; then
    print_status "$GREEN" "✅ Token is valid - /api/users/me works"
    echo "$ME_BODY" | jq '.username, .email' 2>/dev/null || echo "$ME_BODY"
else
    print_status "$RED" "❌ Token validation failed (HTTP $ME_CODE)"
    echo "$ME_BODY" | jq '.' 2>/dev/null || echo "$ME_BODY"
    print_status "$YELLOW" "⚠️  Token is invalid or expired - please re-login"
    exit 1
fi
echo ""

# Step 4: Test /api/users/blocked endpoint
print_status "$BLUE" "Step 4: Testing /api/users/blocked endpoint..."
echo "Request: GET $BACKEND_URL/api/users/blocked?limit=100"
echo ""

BLOCKED_RESPONSE=$(curl -v -s \
    -H "Authorization: Bearer $TOKEN" \
    -H "Content-Type: application/json" \
    "$BACKEND_URL/api/users/blocked?limit=100" 2>&1)

# Extract HTTP code
HTTP_CODE=$(echo "$BLOCKED_RESPONSE" | grep -oP '< HTTP/\d\.\d \K\d+' | head -1)

# Extract response body
RESPONSE_BODY=$(echo "$BLOCKED_RESPONSE" | sed -n '/^{/,/^}/p' | tail -1)

echo "HTTP Status: $HTTP_CODE"
echo "Response Body:"
echo "$RESPONSE_BODY" | jq '.' 2>/dev/null || echo "$RESPONSE_BODY"
echo ""

if [ "$HTTP_CODE" = "200" ]; then
    print_status "$GREEN" "✅ SUCCESS! Endpoint works correctly"
    
    # Count users
    USER_COUNT=$(echo "$RESPONSE_BODY" | jq '.users | length' 2>/dev/null || echo "N/A")
    print_status "$GREEN" "   Blocked users count: $USER_COUNT"
    
elif [ "$HTTP_CODE" = "400" ]; then
    print_status "$RED" "❌ ERROR: 400 Bad Request"
    
    # Check if it's the new debug format or old format
    if echo "$RESPONSE_BODY" | jq -e '.debug' > /dev/null 2>&1; then
        print_status "$GREEN" "✅ Backend has NEW debug logging!"
        print_status "$YELLOW" "Debug info:"
        echo "$RESPONSE_BODY" | jq '.debug' 2>/dev/null
    else
        print_status "$YELLOW" "⚠️  Backend is returning OLD error format"
        print_status "$YELLOW" "⚠️  This means backend CODE WAS NOT RESTARTED!"
        print_status "$RED" "🔥 ACTION REQUIRED: RESTART BACKEND!"
    fi
    
elif [ "$HTTP_CODE" = "401" ]; then
    print_status "$RED" "❌ ERROR: 401 Unauthorized"
    print_status "$YELLOW" "⚠️  Token was rejected by middleware"
    
else
    print_status "$RED" "❌ ERROR: Unexpected HTTP $HTTP_CODE"
fi

echo ""
echo "========================================================================"
echo "📊 Summary"
echo "========================================================================"

if [ "$HTTP_CODE" = "200" ]; then
    print_status "$GREEN" "✅ All tests passed! Endpoint is working correctly."
elif [ "$HTTP_CODE" = "400" ]; then
    if echo "$RESPONSE_BODY" | jq -e '.debug' > /dev/null 2>&1; then
        print_status "$YELLOW" "⚠️  Backend has new code but still returning 400"
        print_status "$YELLOW" "   Check the debug info above for details"
    else
        print_status "$RED" "❌ Backend code was NOT updated/restarted"
        print_status "$YELLOW" "   SOLUTION: Restart backend to apply new logging code"
    fi
elif [ "$HTTP_CODE" = "401" ]; then
    print_status "$RED" "❌ Authentication failed"
    print_status "$YELLOW" "   SOLUTION: Re-login to get a fresh token"
else
    print_status "$RED" "❌ Unexpected error occurred"
fi

echo ""
echo "Next steps:"
if [ "$HTTP_CODE" != "200" ]; then
    if [ "$HTTP_CODE" = "400" ] && ! echo "$RESPONSE_BODY" | jq -e '.debug' > /dev/null 2>&1; then
        echo "  1. RESTART backend: cd custom-backend && go build -o server cmd/server/main.go && ./server"
        echo "  2. Run this test script again"
    else
        echo "  1. Check backend logs for detailed error info"
        echo "  2. Look for lines starting with: [GetBlockedUsers]"
        echo "  3. Share the logs for further analysis"
    fi
fi

echo ""
echo "To check backend logs:"
echo "  # If running locally:"
echo "  tail -f custom-backend/server.log"
echo ""
echo "  # If running in Docker:"
echo "  docker logs -f backend-container-name"
echo ""
