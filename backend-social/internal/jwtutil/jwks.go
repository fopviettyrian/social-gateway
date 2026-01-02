package jwtutil

import (
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"log"
	"math/big"
)

type jwk struct {
	Kty string `json:"kty"` // "RSA"
	Kid string `json:"kid"`
	Use string `json:"use"` // "sig"
	Alg string `json:"alg"` // "RS256"
	N   string `json:"n"`   // base64url(modulus)
	E   string `json:"e"`   // base64url(exponent)
}

type jwks struct {
	Keys []jwk `json:"keys"`
}

func buildJWKS(pub *rsa.PublicKey, kid string) ([]byte, error) {
	n := base64urlUInt(pub.N)
	e := base64urlUInt(big.NewInt(int64(pub.E)))

	j := jwks{
		Keys: []jwk{
			{
				Kty: "RSA",
				Kid: kid,
				Use: "sig",
				Alg: "RS256",
				N:   n,
				E:   e,
			},
		},
	}
	return json.Marshal(j)
}

func base64urlUInt(n *big.Int) string {
	return base64.RawURLEncoding.EncodeToString(n.Bytes())
}

// ExportJWKSJSON – публичный helper.
func ExportJWKSJSON(cfg *Config) ([]byte, error) {
	log.Printf("🔑 [JWKS_EXPORT] Starting JWKS export")
	log.Printf("🔑 [JWKS_EXPORT] Mode: %s, KID: %s", cfg.Mode, cfg.KID)

	if cfg.Mode != SigningModeRS256 || cfg.PublicKey == nil {
		// Для HS256 JWKS не нужен/не имеет смысла
		log.Printf("⚠️  [JWKS_EXPORT] Not RS256 mode or no public key, returning empty JWKS")
		return json.Marshal(jwks{Keys: []jwk{}})
	}

	log.Printf("🔑 [JWKS_EXPORT] Building JWKS with RSA public key...")
	result, err := buildJWKS(cfg.PublicKey, cfg.KID)
	if err != nil {
		log.Printf("❌ [JWKS_EXPORT] Failed to build JWKS: %v", err)
		return nil, err
	}

	log.Printf("✅ [JWKS_EXPORT] Successfully exported JWKS with kid=%s", cfg.KID)
	return result, nil
}
