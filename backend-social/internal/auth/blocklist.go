package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// Blocklist manages JWT token revocation using Redis
type Blocklist struct {
	client *redis.Client
	prefix string
}

// NewBlocklist creates a new blocklist instance
func NewBlocklist(client *redis.Client) *Blocklist {
	return &Blocklist{
		client: client,
		prefix: "jwt:blocked:",
	}
}

// Block adds a token to the blocklist until its expiry time
// The token will be automatically removed from Redis when it expires
func (b *Blocklist) Block(ctx context.Context, jti string, expiresAt time.Time) error {
	key := b.prefix + jti
	ttl := time.Until(expiresAt)

	// If token is already expired, no need to block it
	if ttl <= 0 {
		return nil
	}

	// Store in Redis with TTL matching token expiry
	return b.client.Set(ctx, key, "1", ttl).Err()
}

// IsBlocked checks if a token is currently blocked
func (b *Blocklist) IsBlocked(ctx context.Context, jti string) (bool, error) {
	key := b.prefix + jti
	result, err := b.client.Exists(ctx, key).Result()
	if err != nil {
		return false, fmt.Errorf("redis check failed: %w", err)
	}
	return result > 0, nil
}

// BlockMultiple blocks multiple tokens at once (useful for revoking all user sessions)
func (b *Blocklist) BlockMultiple(ctx context.Context, tokens map[string]time.Time) error {
	if len(tokens) == 0 {
		return nil
	}

	pipe := b.client.Pipeline()

	for jti, expiresAt := range tokens {
		ttl := time.Until(expiresAt)
		if ttl > 0 {
			key := b.prefix + jti
			pipe.Set(ctx, key, "1", ttl)
		}
	}

	_, err := pipe.Exec(ctx)
	return err
}

// Unblock removes a token from the blocklist (useful for testing or admin actions)
func (b *Blocklist) Unblock(ctx context.Context, jti string) error {
	key := b.prefix + jti
	return b.client.Del(ctx, key).Err()
}

// GetBlockedCount returns the number of currently blocked tokens
func (b *Blocklist) GetBlockedCount(ctx context.Context) (int64, error) {
	keys, err := b.client.Keys(ctx, b.prefix+"*").Result()
	if err != nil {
		return 0, err
	}
	return int64(len(keys)), nil
}

// CleanExpired manually removes expired entries (Redis TTL usually handles this automatically)
func (b *Blocklist) CleanExpired(ctx context.Context) (int64, error) {
	// Redis automatically removes expired keys, but this can be used for manual cleanup
	keys, err := b.client.Keys(ctx, b.prefix+"*").Result()
	if err != nil {
		return 0, err
	}

	var deleted int64
	for _, key := range keys {
		ttl, err := b.client.TTL(ctx, key).Result()
		if err != nil {
			continue
		}
		// If TTL is negative, key doesn't exist or has no expiry
		if ttl < 0 {
			if err := b.client.Del(ctx, key).Err(); err == nil {
				deleted++
			}
		}
	}

	return deleted, nil
}
