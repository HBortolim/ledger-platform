// Package auth verifies the RS256 tokens the Wallet Service signs. The vault only ever holds the
// public key, so it can check a token but never create one.
package auth

import (
	"errors"
	"fmt"
	"os"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

var ErrInvalidToken = errors.New("invalid token")

type Claims struct {
	UserID uuid.UUID
	Role   string
}

type Verifier struct {
	publicKey any
}

func NewVerifier(publicKeyPath string) (*Verifier, error) {
	pem, err := os.ReadFile(publicKeyPath) //nolint:gosec // path comes from the service's own config
	if err != nil {
		return nil, fmt.Errorf("read jwt public key: %w", err)
	}
	return NewVerifierFromPEM(pem)
}

func NewVerifierFromPEM(pem []byte) (*Verifier, error) {
	key, err := jwt.ParseRSAPublicKeyFromPEM(pem)
	if err != nil {
		return nil, fmt.Errorf("parse jwt public key: %w", err)
	}
	return &Verifier{publicKey: key}, nil
}

// Verify accepts only RS256 and requires an expiry. Pinning the algorithm closes the classic
// attack where a token is "signed" with HS256 using the public key as the secret.
func (v *Verifier) Verify(token string) (Claims, error) {
	parsed, err := jwt.Parse(token,
		func(*jwt.Token) (any, error) { return v.publicKey, nil },
		jwt.WithValidMethods([]string{"RS256"}),
		jwt.WithExpirationRequired(),
	)
	if err != nil || !parsed.Valid {
		return Claims{}, ErrInvalidToken
	}
	mapClaims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		return Claims{}, ErrInvalidToken
	}
	subject, err := mapClaims.GetSubject()
	if err != nil {
		return Claims{}, ErrInvalidToken
	}
	userID, err := uuid.Parse(subject)
	if err != nil {
		return Claims{}, ErrInvalidToken
	}
	role, _ := mapClaims["role"].(string)
	return Claims{UserID: userID, Role: role}, nil
}
