package tests

import (
	"crypto/rand"
	"crypto/rsa"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// newSigningOnly returns a private key the vault does not trust.
func newSigningOnly(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa key: %v", err)
	}
	return key
}

// mustSign signs with any method; key is a *rsa.PrivateKey for RS256 or the secret bytes for HS256.
func mustSign(t *testing.T, method jwt.SigningMethod, key any, userID uuid.UUID, role string, exp time.Time) string {
	t.Helper()
	claims := jwt.MapClaims{"sub": userID.String(), "role": role, "exp": exp.Unix()}
	signed, err := jwt.NewWithClaims(method, claims).SignedString(key)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return signed
}
