package auth

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// RS256Config contains configuration for RS256 JWT signing
type RS256Config struct {
	PrivateKeyPEM string
	ActiveKID     string
	Issuer        string
	Audience      string
	LeewaySeconds int
}

// RS256Signer holds the parsed private key for signing
type RS256Signer struct {
	privateKey *rsa.PrivateKey
	kid        string
	issuer     string
	audience   string
	leeway     time.Duration
}

// NewRS256Signer creates a new RS256 signer from PEM-encoded private key
func NewRS256Signer(config RS256Config) (*RS256Signer, error) {
	// Parse PEM-encoded private key
	block, _ := pem.Decode([]byte(config.PrivateKeyPEM))
	if block == nil {
		return nil, fmt.Errorf("failed to decode PEM block containing private key")
	}

	// Try parsing as PKCS1
	privateKey, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		// Try parsing as PKCS8
		keyInterface, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("failed to parse private key: %w", err)
		}
		var ok bool
		privateKey, ok = keyInterface.(*rsa.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("parsed key is not RSA private key")
		}
	}

	// Validate key size (should be 3072 bits)
	keySize := privateKey.N.BitLen()
	if keySize < 2048 {
		return nil, fmt.Errorf("RSA key size too small: %d bits (minimum: 2048)", keySize)
	}

	leeway := time.Duration(config.LeewaySeconds) * time.Second
	if leeway == 0 {
		leeway = 60 * time.Second // Default 60s leeway
	}

	return &RS256Signer{
		privateKey: privateKey,
		kid:        config.ActiveKID,
		issuer:     config.Issuer,
		audience:   config.Audience,
		leeway:     leeway,
	}, nil
}

// GenerateAccessTokenRS256 creates a new RS256-signed JWT access token with KID in header
func (s *RS256Signer) GenerateAccessTokenRS256(
	userID uuid.UUID,
	username, email, role string,
	tokenVersion int,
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
			Issuer:    s.issuer,
			Audience:  jwt.ClaimStrings{s.audience},
			Subject:   userID.String(),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now.Add(-1 * s.leeway)), // NBF with leeway
			ID:        sessionJTI.String(),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)

	// CRITICAL: Add KID to header for key rotation support
	token.Header["kid"] = s.kid

	// SECURITY: Verify algorithm before signing
	if token.Method.Alg() != jwt.SigningMethodRS256.Alg() {
		return "", fmt.Errorf("unexpected signing algorithm: %s", token.Method.Alg())
	}

	return token.SignedString(s.privateKey)
}

// GenerateRefreshTokenRS256 creates a new RS256-signed refresh token with KID
func (s *RS256Signer) GenerateRefreshTokenRS256(
	userID uuid.UUID,
	expiryDays int,
) (string, uuid.UUID, error) {
	now := time.Now().UTC()
	expiresAt := now.Add(time.Duration(expiryDays) * 24 * time.Hour)
	jti := uuid.New()

	claims := &jwt.RegisteredClaims{
		Issuer:    s.issuer,
		Audience:  jwt.ClaimStrings{s.audience},
		Subject:   userID.String(),
		ExpiresAt: jwt.NewNumericDate(expiresAt),
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now.Add(-1 * s.leeway)),
		ID:        jti.String(),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)

	// Add KID to header
	token.Header["kid"] = s.kid

	// SECURITY: Verify algorithm
	if token.Method.Alg() != jwt.SigningMethodRS256.Alg() {
		return "", uuid.Nil, fmt.Errorf("unexpected signing algorithm: %s", token.Method.Alg())
	}

	signedToken, err := token.SignedString(s.privateKey)
	return signedToken, jti, err
}

// GenerateTokenPairRS256 creates both access and refresh tokens using RS256
func (s *RS256Signer) GenerateTokenPairRS256(
	userID uuid.UUID,
	username, email, role string,
	tokenVersion int,
	accessExpiry, refreshExpiry int,
) (*TokenPairWithJTI, error) {
	// Generate JTI first (used for both access and refresh)
	jti := uuid.New()

	// Create RS256 access token
	accessToken, err := s.GenerateAccessTokenRS256(
		userID, username, email, role,
		tokenVersion,
		accessExpiry,
		jti,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to generate RS256 access token: %w", err)
	}

	// Create RS256 refresh token
	refreshToken, refreshJTI, err := s.GenerateRefreshTokenRS256(userID, refreshExpiry)
	if err != nil {
		return nil, fmt.Errorf("failed to generate RS256 refresh token: %w", err)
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

// GetPublicKey returns the RSA public key (for local verification or JWKS generation)
func (s *RS256Signer) GetPublicKey() *rsa.PublicKey {
	return &s.privateKey.PublicKey
}

// GetKID returns the active Key ID
func (s *RS256Signer) GetKID() string {
	return s.kid
}

// ValidateRS256Token validates an RS256 token using the public key (for local testing)
// In production, verifiers should use JWKS endpoint instead
func (s *RS256Signer) ValidateRS256Token(tokenString string) (*JWTClaimsEnhanced, error) {
	token, err := jwt.ParseWithClaims(tokenString, &JWTClaimsEnhanced{}, func(token *jwt.Token) (interface{}, error) {
		// SECURITY: Algorithm pinning - only RS256
		if token.Method.Alg() != jwt.SigningMethodRS256.Alg() {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}

		// Verify KID matches
		kid, ok := token.Header["kid"].(string)
		if !ok {
			return nil, fmt.Errorf("missing kid in token header")
		}
		if kid != s.kid {
			return nil, fmt.Errorf("unknown kid: %s (expected: %s)", kid, s.kid)
		}

		return &s.privateKey.PublicKey, nil
	})

	if err != nil {
		return nil, fmt.Errorf("invalid RS256 token: %w", err)
	}

	if claims, ok := token.Claims.(*JWTClaimsEnhanced); ok && token.Valid {
		// Validate issuer
		if claims.Issuer != s.issuer {
			return nil, fmt.Errorf("invalid issuer: %s", claims.Issuer)
		}

		// Validate audience
		if len(claims.Audience) == 0 || claims.Audience[0] != s.audience {
			return nil, fmt.Errorf("invalid audience: %v", claims.Audience)
		}

		return claims, nil
	}

	return nil, fmt.Errorf("invalid token claims")
}

// GenerateJWKS generates JWKS from the signer's public key
func (s *RS256Signer) GenerateJWKS() (*JWKS, error) {
	return GenerateJWKS(&s.privateKey.PublicKey, s.kid)
}
