package auth

import (
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// JWTClaimsEnhanced - улучшенные claims с полной поддержкой стандартов JWT
type JWTClaimsEnhanced struct {
	UserID       uuid.UUID `json:"user_id"`
	Username     string    `json:"username"`
	Email        string    `json:"email"`
	Role         string    `json:"role"`
	TokenVersion int       `json:"token_version,omitempty"` // Для массовой инвалидации
	jwt.RegisteredClaims
}

// GenerateAccessTokenEnhanced создает улучшенный JWT access token с полными стандартными полями
// Включает: iss (issuer), aud (audience), sub, exp, nbf, iat, jti
func GenerateAccessTokenEnhanced(
	userID uuid.UUID,
	username, email, role string,
	tokenVersion int,
	secret string,
	expiryMinutes int,
	sessionJTI uuid.UUID,
) (string, error) {
	now := time.Now().UTC()
	expiresAt := now.Add(time.Duration(expiryMinutes) * time.Minute)

	claims := &JWTClaimsEnhanced{
		UserID:       userID,
		Username:     username,
		Email:        email,
		Role:         role,
		TokenVersion: tokenVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    "tyriantrade-auth",              // Стандартный issuer для всех токенов
			Audience:  jwt.ClaimStrings{"tyriantrade"}, // Аудитория
			Subject:   userID.String(),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now.Add(-1 * time.Minute)), // 1 минута leeway для nbf
			ID:        sessionJTI.String(),                           // JTI = session ID
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)

	// SECURITY: Явная проверка алгоритма
	if token.Method.Alg() != jwt.SigningMethodHS256.Alg() {
		return "", fmt.Errorf("unexpected signing algorithm: %s", token.Method.Alg())
	}

	return token.SignedString([]byte(secret))
}

// GenerateTokenPairEnhanced создает пару токенов с улучшенными claims
func GenerateTokenPairEnhanced(
	userID uuid.UUID,
	username, email, role string,
	tokenVersion int,
	accessSecret, refreshSecret string,
	accessExpiry, refreshExpiry int,
) (*TokenPairWithJTI, error) {
	// Generate JTI first (used for both access and refresh)
	jti := uuid.New()

	// Create enhanced access token
	accessToken, err := GenerateAccessTokenEnhanced(
		userID, username, email, role,
		tokenVersion,
		accessSecret,
		accessExpiry,
		jti,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to generate access token: %w", err)
	}

	// Create refresh token with same JTI
	refreshToken, refreshJTI, err := GenerateRefreshTokenEnhanced(
		userID,
		refreshSecret,
		refreshExpiry,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to generate refresh token: %w", err)
	}

	return &TokenPairWithJTI{
		TokenPair: &TokenPair{
			AccessToken:  accessToken,
			RefreshToken: refreshToken,
			ExpiresIn:    int64(accessExpiry * 60), // convert minutes to seconds
		},
		RefreshJTI: refreshJTI,
	}, nil
}

// GenerateRefreshTokenEnhanced создает улучшенный refresh token с iss/aud
func GenerateRefreshTokenEnhanced(userID uuid.UUID, secret string, expiryDays int) (string, uuid.UUID, error) {
	now := time.Now().UTC()
	expiresAt := now.Add(time.Duration(expiryDays) * 24 * time.Hour)
	jti := uuid.New()

	claims := &jwt.RegisteredClaims{
		Issuer:    "tyriantrade-auth",
		Audience:  jwt.ClaimStrings{"tyriantrade"},
		Subject:   userID.String(),
		ExpiresAt: jwt.NewNumericDate(expiresAt),
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now.Add(-1 * time.Minute)),
		ID:        jti.String(),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)

	// SECURITY: Явная проверка алгоритма
	if token.Method.Alg() != jwt.SigningMethodHS256.Alg() {
		return "", uuid.Nil, fmt.Errorf("unexpected signing algorithm: %s", token.Method.Alg())
	}

	signedToken, err := token.SignedString([]byte(secret))
	return signedToken, jti, err
}

// ValidateAccessTokenEnhanced валидирует улучшенный access token с проверкой iss/aud
func ValidateAccessTokenEnhanced(tokenString, secret string) (*JWTClaimsEnhanced, error) {
	token, err := jwt.ParseWithClaims(tokenString, &JWTClaimsEnhanced{}, func(token *jwt.Token) (interface{}, error) {
		// SECURITY: Пиннинг алгоритма - только HS256
		if token.Method.Alg() != jwt.SigningMethodHS256.Alg() {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return []byte(secret), nil
	})

	if err != nil {
		return nil, fmt.Errorf("invalid token: %w", err)
	}

	if claims, ok := token.Claims.(*JWTClaimsEnhanced); ok && token.Valid {
		// Дополнительная проверка issuer
		if claims.Issuer != "tyriantrade-auth" {
			return nil, fmt.Errorf("invalid issuer: %s", claims.Issuer)
		}

		// Дополнительная проверка audience
		if len(claims.Audience) == 0 || claims.Audience[0] != "tyriantrade" {
			return nil, fmt.Errorf("invalid audience: %v", claims.Audience)
		}

		return claims, nil
	}

	return nil, fmt.Errorf("invalid token claims")
}

// ValidateRefreshTokenEnhanced валидирует refresh token с проверкой iss/aud
func ValidateRefreshTokenEnhanced(tokenString, secret string) (*RefreshTokenClaims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &jwt.RegisteredClaims{}, func(token *jwt.Token) (interface{}, error) {
		// SECURITY: Пиннинг алгоритма
		if token.Method.Alg() != jwt.SigningMethodHS256.Alg() {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return []byte(secret), nil
	})

	if err != nil {
		return nil, fmt.Errorf("invalid refresh token: %w", err)
	}

	if claims, ok := token.Claims.(*jwt.RegisteredClaims); ok && token.Valid {
		// Проверка issuer
		if claims.Issuer != "tyriantrade-auth" {
			return nil, fmt.Errorf("invalid issuer: %s", claims.Issuer)
		}

		// Проверка audience
		if len(claims.Audience) == 0 || claims.Audience[0] != "tyriantrade" {
			return nil, fmt.Errorf("invalid audience: %v", claims.Audience)
		}

		userID, err := uuid.Parse(claims.Subject)
		if err != nil {
			return nil, fmt.Errorf("invalid user ID in token: %w", err)
		}

		jti, err := uuid.Parse(claims.ID)
		if err != nil {
			return nil, fmt.Errorf("invalid JTI in token: %w", err)
		}

		return &RefreshTokenClaims{
			UserID: userID,
			JTI:    jti,
		}, nil
	}

	return nil, fmt.Errorf("invalid refresh token claims")
}
