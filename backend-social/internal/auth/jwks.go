package auth

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"math/big"
)

// JWK represents a JSON Web Key
type JWK struct {
	Kty string `json:"kty"` // Key Type (RSA)
	Use string `json:"use"` // Public Key Use (sig)
	Alg string `json:"alg"` // Algorithm (RS256)
	Kid string `json:"kid"` // Key ID
	N   string `json:"n"`   // Modulus (base64url)
	E   string `json:"e"`   // Exponent (base64url)
}

// JWKS represents a JSON Web Key Set
type JWKS struct {
	Keys []JWK `json:"keys"`
}

// GenerateJWKS creates JWKS from RSA public key
func GenerateJWKS(publicKey *rsa.PublicKey, kid string) (*JWKS, error) {
	// Convert modulus to base64url
	nBytes := publicKey.N.Bytes()
	n := base64.RawURLEncoding.EncodeToString(nBytes)

	// Convert exponent to base64url
	eBytes := big.NewInt(int64(publicKey.E)).Bytes()
	e := base64.RawURLEncoding.EncodeToString(eBytes)

	jwk := JWK{
		Kty: "RSA",
		Use: "sig",
		Alg: "RS256",
		Kid: kid,
		N:   n,
		E:   e,
	}

	return &JWKS{Keys: []JWK{jwk}}, nil
}

// ParseRSAPrivateKey parses PEM or base64 encoded RSA private key
func ParseRSAPrivateKey(keyData string) (*rsa.PrivateKey, error) {
	// Try PEM first
	block, _ := pem.Decode([]byte(keyData))
	if block != nil {
		return x509.ParsePKCS1PrivateKey(block.Bytes)
	}

	// Try base64
	decoded, err := base64.StdEncoding.DecodeString(keyData)
	if err != nil {
		return nil, fmt.Errorf("failed to decode key: %w", err)
	}

	return x509.ParsePKCS1PrivateKey(decoded)
}

// ParseRSAPublicKey parses PEM or base64 encoded RSA public key
func ParseRSAPublicKey(keyData string) (*rsa.PublicKey, error) {
	// Try PEM first
	block, _ := pem.Decode([]byte(keyData))
	if block != nil {
		pub, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return nil, err
		}
		return pub.(*rsa.PublicKey), nil
	}

	// Try base64
	decoded, err := base64.StdEncoding.DecodeString(keyData)
	if err != nil {
		return nil, fmt.Errorf("failed to decode key: %w", err)
	}

	pub, err := x509.ParsePKIXPublicKey(decoded)
	if err != nil {
		return nil, err
	}
	return pub.(*rsa.PublicKey), nil
}
