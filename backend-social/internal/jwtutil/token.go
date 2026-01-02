package jwtutil

import (
	"log"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// CustomClaims – то, что реально лежит в токене.
type CustomClaims struct {
	UserID       string `json:"user_id"`
	Email        string `json:"email,omitempty"`
	Role         string `json:"role,omitempty"`
	TokenUUID    string `json:"token_uuid"`
	TokenVersion int    `json:"token_version,omitempty"`
	jwt.RegisteredClaims
}

type TokenPair struct {
	AccessToken    string
	RefreshToken   string
	AccessJTI      string
	RefreshJTI     string
	AccessUUID     string
	RefreshUUID    string
	UserID         string
	AccessExpires  time.Time
	RefreshExpires time.Time
	ExpiresIn      int64 // для обратной совместимости
}

// GenerateTokenPair – генерирует пару токенов и заполняет все поля, чтобы потом
// сохранить в Redis/БД для revocation.
func GenerateTokenPair(cfg *Config, userID, email, role string, tokenVersion int) (*TokenPair, error) {
	now := time.Now().UTC()

	accessUUID := uuid.NewString()
	refreshUUID := uuid.NewString()
	accessJTI := uuid.NewString()
	refreshJTI := uuid.NewString()

	accessExp := now.Add(cfg.AccessTTL)
	refreshExp := now.Add(cfg.RefreshTTL)

	log.Printf("🔐 [JWTUTIL-GEN] ========== TOKEN GENERATION START ==========")
	log.Printf("🔐 [JWTUTIL-GEN] Config:")
	log.Printf("   Mode: %s", cfg.Mode)
	log.Printf("   KID: %s", cfg.KID)
	log.Printf("   Issuer: %s", cfg.Issuer)
	log.Printf("   Audience: %s", cfg.Audience)
	log.Printf("   AccessTTL: %v", cfg.AccessTTL)
	log.Printf("   RefreshTTL: %v", cfg.RefreshTTL)
	log.Printf("🔐 [JWTUTIL-GEN] User Info:")
	log.Printf("   UserID: %s", userID)
	log.Printf("   Email: %s", email)
	log.Printf("   Role: %s", role)
	log.Printf("🔐 [JWTUTIL-GEN] Timestamps:")
	log.Printf("   Now (UTC): %s", now.Format(time.RFC3339))
	log.Printf("   Access Expires: %s", accessExp.Format(time.RFC3339))
	log.Printf("   Refresh Expires: %s", refreshExp.Format(time.RFC3339))

	accessClaims := CustomClaims{
		UserID:       userID,
		Email:        email,
		Role:         role,
		TokenUUID:    accessUUID,
		TokenVersion: tokenVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    cfg.Issuer,
			Audience:  jwt.ClaimStrings{cfg.Audience},
			Subject:   userID,
			ID:        accessJTI,
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(accessExp),
		},
	}
	
	log.Printf("🔐 [JWTUTIL-GEN] Access Token Claims:")
	log.Printf("   JTI (ID): %s", accessJTI)
	log.Printf("   UUID: %s", accessUUID)
	log.Printf("   Subject: %s", accessClaims.Subject)
	log.Printf("   Issuer: %s", accessClaims.Issuer)
	log.Printf("   Audience: %v", accessClaims.Audience)

	refreshClaims := CustomClaims{
		UserID:       userID,
		Email:        email,
		Role:         role,
		TokenUUID:    refreshUUID,
		TokenVersion: tokenVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    cfg.Issuer,
			Audience:  jwt.ClaimStrings{cfg.Audience},
			Subject:   userID,
			ID:        refreshJTI,
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(refreshExp),
		},
	}

	accessToken, err := signClaims(cfg, &accessClaims)
	if err != nil {
		return nil, err
	}
	refreshToken, err := signClaims(cfg, &refreshClaims)
	if err != nil {
		return nil, err
	}

	// ExpiresIn для обратной совместимости (в секундах)
	expiresIn := int64(cfg.AccessTTL.Seconds())

	return &TokenPair{
		AccessToken:    accessToken,
		RefreshToken:   refreshToken,
		AccessJTI:      accessJTI,
		RefreshJTI:     refreshJTI,
		AccessUUID:     accessUUID,
		RefreshUUID:    refreshUUID,
		UserID:         userID,
		AccessExpires:  accessExp,
		RefreshExpires: refreshExp,
		ExpiresIn:      expiresIn,
	}, nil
}

func signClaims(cfg *Config, claims *CustomClaims) (string, error) {
	var (
		method jwt.SigningMethod
		key    interface{}
	)

	switch cfg.Mode {
	case SigningModeRS256:
		method = jwt.SigningMethodRS256
		key = cfg.PrivateKey
	case SigningModeHS256:
		method = jwt.SigningMethodHS256
		key = cfg.HMACSecret
	default:
		return "", jwt.ErrInvalidKey
	}

	token := jwt.NewWithClaims(method, claims)
	if cfg.Mode == SigningModeRS256 {
		// Добавляем kid в header для JWKS
		token.Header["kid"] = cfg.KID
	}
	return token.SignedString(key)
}

// ParseAndValidate – парсит токен и возвращает CustomClaims (для refresh / debug).
func ParseAndValidate(cfg *Config, tokenStr string) (*CustomClaims, error) {
	log.Printf("🔍 [JWT_DEBUG] Starting token validation (mode: %s)", cfg.Mode)

	parser := jwt.NewParser(jwt.WithValidMethods([]string{string(cfg.Mode)}))

	claims := &CustomClaims{}
	token, err := parser.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (interface{}, error) {
		switch cfg.Mode {
		case SigningModeRS256:
			log.Printf("🔍 [JWT_DEBUG] Using RS256 validation")
			return cfg.PublicKey, nil
		case SigningModeHS256:
			log.Printf("🔍 [JWT_DEBUG] Using HS256 validation")
			return cfg.HMACSecret, nil
		default:
			log.Printf("❌ [JWT_DEBUG] Invalid signing mode: %s", cfg.Mode)
			return nil, jwt.ErrInvalidKey
		}
	})
	if err != nil {
		log.Printf("❌ [JWT_DEBUG] Token parsing failed: %v", err)
		if claims != nil {
			log.Printf("   Issuer: %s", claims.Issuer)
			log.Printf("   Audience: %v", claims.Audience)
			log.Printf("   UserID: %s", claims.UserID)
		}
		return nil, err
	}
	if !token.Valid {
		log.Printf("❌ [JWT_DEBUG] Token is invalid")
		return nil, jwt.ErrTokenInvalidClaims
	}

	log.Printf("✅ [JWT_DEBUG] Token validation successful")
	log.Printf("   UserID: %s", claims.UserID)
	log.Printf("   Email: %s", claims.Email)
	log.Printf("   Role: %s", claims.Role)

	return claims, nil
}
