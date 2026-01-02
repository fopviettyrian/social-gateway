# Multi-stage build for optimal image size
# Stage 1: Build the application
FROM golang:1.24-alpine AS builder

# Build argument for cache busting
ARG BUILD_TIME

# Install build dependencies including libwebp for go-webp library
RUN apk add --no-cache git make gcc musl-dev libwebp-dev

# Set working directory
WORKDIR /app

# Copy go mod files
COPY go.mod go.sum ./

# Download dependencies with caching
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

# Copy source code
COPY . .

# Build the application with caching
# CGO_ENABLED=1 required for go-webp library
# Architecture set by --platform flag in docker build command
# -ldflags for smaller binary size
# BUILD_TIME embedded in binary to ensure unique builds
RUN --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/go/pkg/mod \
    CGO_ENABLED=1 GOOS=linux go build \
    -ldflags="-w -s -X main.buildTime=${BUILD_TIME}" \
    -o /app/server \
    ./cmd/server

# Stage 2: Runtime image
FROM alpine:latest

# Install runtime dependencies:
# - ca-certificates: for HTTPS
# - tzdata: timezone data
# - libwebp: for WebP image support
# - curl: for health checks
# - ffmpeg: for video processing (transcode, thumbnails, metadata, Safari compatibility)
RUN apk --no-cache add ca-certificates tzdata libwebp curl ffmpeg

# Set timezone to UTC
ENV TZ=UTC

# Create non-root user for security
RUN addgroup -g 1000 appuser && \
    adduser -D -u 1000 -G appuser appuser

# Set working directory
WORKDIR /app

# Copy binary from builder
COPY --from=builder /app/server .

# Copy migrations (if needed at runtime)
COPY --from=builder /app/internal/database/migrations ./migrations

# Copy email templates (required for email functionality)
COPY --from=builder /app/templates ./templates

# Create directory for Apple keys and copy the key file
RUN mkdir -p /app/apple-keys
COPY AuthKey_4QUQ4U396S.p8 /app/apple-keys/
RUN chmod 600 /app/apple-keys/AuthKey_4QUQ4U396S.p8

# Change ownership to non-root user
RUN chown -R appuser:appuser /app

# Switch to non-root user
USER appuser

# Expose port
EXPOSE 8080

# Health check - increased timeouts for production stability
HEALTHCHECK --interval=30s --timeout=10s --start-period=60s --retries=5 \
    CMD wget --no-verbose --tries=1 --spider http://localhost:8080/health || exit 1

# Run the application
CMD ["./server"]
