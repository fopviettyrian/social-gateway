#!/bin/bash

echo "════════════════════════════════════════════════════════"
echo "🔨 REBUILDING BACKEND WITH DEBUG LOGS"
echo "════════════════════════════════════════════════════════"
echo ""

# Stop any running backend
echo "🛑 Stopping any running backend processes..."
pkill -f "bin/server" 2>/dev/null || true
sleep 1

# Clean old binary
echo "🧹 Removing old binary..."
rm -f bin/server

# Build new binary
echo "🔨 Building new backend binary..."
echo ""
go build -o bin/server cmd/server/main.go

if [ $? -eq 0 ]; then
    echo ""
    echo "✅ Build successful!"
    echo ""
    echo "════════════════════════════════════════════════════════"
    echo "🚀 STARTING BACKEND WITH DEBUG LOGS"
    echo "════════════════════════════════════════════════════════"
    echo ""
    echo "Watch for these log patterns when you create a post:"
    echo "  - [CreatePost DEBUG] Request received"
    echo "  - [CreatePost DEBUG] TaggedUserIds: [...] (length: X)"
    echo "  - [NotificationService] CreateNotification START"
    echo "  - [WebSocket Publisher] PublishNotification START"
    echo ""
    echo "Press Ctrl+C to stop the server"
    echo ""
    echo "════════════════════════════════════════════════════════"
    echo ""
    
    # Start the server
    ./bin/server
else
    echo ""
    echo "❌ Build failed! Check the errors above."
    exit 1
fi
