#!/bin/bash

# Mention Notification Fix - Rebuild & Restart Script
# Date: 31 Dec 2025

echo "=========================================="
echo "🔧 Rebuilding Backend with Mention Notifications"
echo "=========================================="
echo ""

# Stop old backend process
echo "1️⃣  Stopping old backend process..."
pkill -f "bin/server" 2>/dev/null
pkill -f "custom-backend" 2>/dev/null
sleep 2
echo "   ✅ Old process stopped"
echo ""

# Rebuild
echo "2️⃣  Building new backend binary..."
go build -o bin/server cmd/server/main.go

if [ $? -eq 0 ]; then
    echo "   ✅ Build successful!"
else
    echo "   ❌ Build failed!"
    exit 1
fi
echo ""

# Start new backend
echo "3️⃣  Starting new backend..."
echo "   📡 Backend will run on http://localhost:8080"
echo "   🔍 Watch for mention notification logs..."
echo ""
echo "=========================================="
echo "Expected logs when you create post with @mention:"
echo "  [CreatePost DEBUG] Sending mention notifications"
echo "  [NotificationService] CreateNotification START"
echo "  [WebSocket Publisher] Redis Publish SUCCESS"
echo "=========================================="
echo ""

./bin/server
