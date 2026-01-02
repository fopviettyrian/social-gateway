package jwtutil

import (
	"crypto/rsa"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type SigningMode string

const (
	SigningModeRS256 SigningMode = "RS256"
	SigningModeHS256 SigningMode = "HS256"
)

type Config struct {
	Mode       SigningMode
	PrivateKey *rsa.PrivateKey
	PublicKey  *rsa.PublicKey
	HMACSecret []byte

	KID      string
	Issuer   string
	Audience string

	AccessTTL  time.Duration
	RefreshTTL time.Duration
}

// LoadFromEnv загружает конфиг из переменных окружения.
//
// Обязательные переменные:
//   - JWT_ALG=RS256 или HS256
//   - JWT_ISSUER, JWT_AUDIENCE
//   - JWT_ACCESS_TTL (например "15m")
//   - JWT_REFRESH_TTL (например "720h")
//   - JWT_KID (для RS256)
//
// Для RS256:
//   - либо JWT_PRIVATE_KEY_PEM_B64 (base64(PKCS1/PKCS8 PEM))
//   - либо JWT_PRIVATE_KEY_PEM (сырой PEM)
//
// Для HS256:
//   - JWT_HS256_SECRET
func LoadFromEnv() (*Config, error) {
	log.Printf("🔧 [JWT_CONFIG] ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	log.Printf("🔧 [JWT_CONFIG] Starting JWT configuration load from ENV")

	// Поддержка обоих вариантов имен переменных
	alg := os.Getenv("JWT_MODE")
	log.Printf("🔧 [JWT_CONFIG] JWT_MODE=%q", alg)
	if alg == "" {
		alg = os.Getenv("JWT_ALG")
		log.Printf("🔧 [JWT_CONFIG] JWT_MODE empty, trying JWT_ALG=%q", alg)
	}
	if alg == "" {
		alg = "RS256"
		log.Printf("🔧 [JWT_CONFIG] Both empty, using default: RS256")
	}

	kid := os.Getenv("RS256_KID")
	log.Printf("🔧 [JWT_CONFIG] RS256_KID=%q", kid)
	if kid == "" {
		kid = os.Getenv("JWT_KID")
		log.Printf("🔧 [JWT_CONFIG] RS256_KID empty, trying JWT_KID=%q", kid)
	}

	issuer := os.Getenv("JWT_ISSUER")
	audience := os.Getenv("JWT_AUDIENCE")
	log.Printf("🔧 [JWT_CONFIG] JWT_ISSUER=%q", issuer)
	log.Printf("🔧 [JWT_CONFIG] JWT_AUDIENCE=%q", audience)

	cfg := &Config{
		Mode:     SigningMode(alg),
		Issuer:   issuer,
		Audience: audience,
		KID:      kid,
	}

	if cfg.Issuer == "" || cfg.Audience == "" {
		log.Printf("❌ [JWT_CONFIG] Missing required ENV: issuer=%q, audience=%q", cfg.Issuer, cfg.Audience)
		return nil, errors.New("JWT_ISSUER и JWT_AUDIENCE обязательны")
	}

	var err error
	accessTTL := os.Getenv("JWT_ACCESS_TTL")
	if accessTTL == "" {
		accessTTL = "15m" // default
		log.Printf("🔧 [JWT_CONFIG] JWT_ACCESS_TTL empty, using default: 15m")
	} else {
		log.Printf("🔧 [JWT_CONFIG] JWT_ACCESS_TTL=%q", accessTTL)
	}
	cfg.AccessTTL, err = time.ParseDuration(accessTTL)
	if err != nil {
		log.Printf("❌ [JWT_CONFIG] Failed to parse JWT_ACCESS_TTL: %v", err)
		return nil, fmt.Errorf("JWT_ACCESS_TTL: %w", err)
	}

	refreshTTL := os.Getenv("JWT_REFRESH_TTL")
	if refreshTTL == "" {
		refreshTTL = "720h" // default 30 days
		log.Printf("🔧 [JWT_CONFIG] JWT_REFRESH_TTL empty, using default: 720h")
	} else {
		log.Printf("🔧 [JWT_CONFIG] JWT_REFRESH_TTL=%q", refreshTTL)
	}
	cfg.RefreshTTL, err = time.ParseDuration(refreshTTL)
	if err != nil {
		log.Printf("❌ [JWT_CONFIG] Failed to parse JWT_REFRESH_TTL: %v", err)
		return nil, fmt.Errorf("JWT_REFRESH_TTL: %w", err)
	}

	log.Printf("🔧 [JWT_CONFIG] TTL settings: Access=%v, Refresh=%v", cfg.AccessTTL, cfg.RefreshTTL)

	switch cfg.Mode {
	case SigningModeRS256:
		log.Printf("🔧 [JWT_CONFIG] Mode: RS256 (asymmetric)")
		if cfg.KID == "" {
			log.Printf("❌ [JWT_CONFIG] RS256 mode requires KID")
			return nil, errors.New("для RS256 обязателен JWT_KID")
		}
		log.Printf("🔧 [JWT_CONFIG] Loading RSA private key...")
		priv, pub, err := loadRSAPrivateFromEnv()
		if err != nil {
			log.Printf("❌ [JWT_CONFIG] Failed to load RSA key: %v", err)
			return nil, err
		}
		cfg.PrivateKey = priv
		cfg.PublicKey = pub
		log.Printf("✅ [JWT_CONFIG] RSA keys loaded successfully")
	case SigningModeHS256:
		log.Printf("🔧 [JWT_CONFIG] Mode: HS256 (symmetric)")
		secret := os.Getenv("JWT_HS256_SECRET")
		if secret == "" {
			log.Printf("❌ [JWT_CONFIG] HS256 mode requires JWT_HS256_SECRET")
			return nil, errors.New("JWT_HS256_SECRET обязателен при HS256")
		}
		cfg.HMACSecret = []byte(secret)
		log.Printf("✅ [JWT_CONFIG] HS256 secret loaded (length: %d)", len(secret))
	default:
		log.Printf("❌ [JWT_CONFIG] Unknown JWT mode: %s", alg)
		return nil, fmt.Errorf("неизвестный JWT_ALG: %s", alg)
	}

	log.Printf("✅ [JWT_CONFIG] Configuration loaded successfully:")
	log.Printf("   Mode: %s", cfg.Mode)
	log.Printf("   KID: %s", cfg.KID)
	log.Printf("   Issuer: %s", cfg.Issuer)
	log.Printf("   Audience: %s", cfg.Audience)
	log.Printf("   Access TTL: %v", cfg.AccessTTL)
	log.Printf("   Refresh TTL: %v", cfg.RefreshTTL)
	log.Printf("🔧 [JWT_CONFIG] ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	return cfg, nil
}

func loadRSAPrivateFromEnv() (*rsa.PrivateKey, *rsa.PublicKey, error) {
	log.Printf("🔑 [RSA_LOAD] Attempting to load RSA private key from ENV")

	b64 := os.Getenv("JWT_PRIVATE_KEY_PEM_B64")
	var pemBytes []byte
	if b64 != "" {
		log.Printf("🔑 [RSA_LOAD] Found JWT_PRIVATE_KEY_PEM_B64 (length: %d)", len(b64))
		decoded, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			log.Printf("❌ [RSA_LOAD] Failed to decode base64: %v", err)
			return nil, nil, fmt.Errorf("ошибка decode JWT_PRIVATE_KEY_PEM_B64: %w", err)
		}
		pemBytes = decoded
		log.Printf("🔑 [RSA_LOAD] Decoded PEM (length: %d bytes)", len(pemBytes))
	} else {
		log.Printf("🔑 [RSA_LOAD] JWT_PRIVATE_KEY_PEM_B64 not found, trying alternatives")
		// Попробовать разные варианты имен
		pemStr := os.Getenv("RS256_PRIVATE_PEM")
		if pemStr != "" {
			log.Printf("🔑 [RSA_LOAD] Found RS256_PRIVATE_PEM (length: %d)", len(pemStr))
		} else {
			pemStr = os.Getenv("JWT_PRIVATE_KEY_PEM")
			if pemStr != "" {
				log.Printf("🔑 [RSA_LOAD] Found JWT_PRIVATE_KEY_PEM (length: %d)", len(pemStr))
			}
		}
		if pemStr == "" {
			log.Printf("❌ [RSA_LOAD] No RSA private key found in ENV")
			return nil, nil, errors.New("нужно RS256_PRIVATE_PEM, JWT_PRIVATE_KEY_PEM_B64 или JWT_PRIVATE_KEY_PEM")
		}
		pemBytes = []byte(pemStr)
	}

	log.Printf("🔑 [RSA_LOAD] Parsing RSA private key from PEM...")
	priv, err := jwt.ParseRSAPrivateKeyFromPEM(pemBytes)
	if err != nil {
		log.Printf("❌ [RSA_LOAD] Failed to parse PEM: %v", err)
		return nil, nil, fmt.Errorf("ParseRSAPrivateKeyFromPEM: %w", err)
	}

	log.Printf("✅ [RSA_LOAD] RSA private key parsed successfully")
	log.Printf("   Key size: %d bits", priv.N.BitLen())
	return priv, &priv.PublicKey, nil
}
