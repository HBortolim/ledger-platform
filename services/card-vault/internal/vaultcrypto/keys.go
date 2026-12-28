// Package vaultcrypto encrypts and indexes card numbers and derives CVVs. Its errors never contain
// a key, a number or a CVV.
package vaultcrypto

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"fmt"

	"github.com/google/uuid"
)

const keySize = 32

// Keys holds one key per purpose, so that a leaked index or CVV key does not decrypt card numbers.
type Keys struct {
	enc   []byte
	index []byte
	cvv   []byte
}

// LoadKeys reads three different base64-encoded 32-byte keys.
func LoadKeys(getenv func(string) string) (Keys, error) {
	var keys Keys
	vars := []struct {
		name string
		dst  *[]byte
	}{
		{"VAULT_ENC_KEY", &keys.enc},
		{"VAULT_INDEX_KEY", &keys.index},
		{"VAULT_CVV_KEY", &keys.cvv},
	}
	for i, v := range vars {
		key, err := decodeKey(v.name, getenv(v.name))
		if err != nil {
			return Keys{}, err
		}
		for _, earlier := range vars[:i] {
			if bytes.Equal(key, *earlier.dst) {
				return Keys{}, fmt.Errorf("%s and %s must be different keys", earlier.name, v.name)
			}
		}
		*v.dst = key
	}
	return keys, nil
}

func decodeKey(name, encoded string) ([]byte, error) {
	if encoded == "" {
		return nil, fmt.Errorf("%s is required", name)
	}
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("%s is not valid base64", name)
	}
	if len(key) != keySize {
		return nil, fmt.Errorf("%s must be %d bytes, got %d", name, keySize, len(key))
	}
	return key, nil
}

// Encrypt returns nonce(12) || ciphertext || tag(16). The card id is authenticated but not stored, so
// a blob copied to another card's row does not decrypt.
func (k Keys) Encrypt(number string, cardID uuid.UUID) ([]byte, error) {
	aead, err := k.aead()
	if err != nil {
		return nil, fmt.Errorf("encrypt card number: %w", err)
	}
	return aead.Seal(nil, nil, []byte(number), cardID[:]), nil
}

// Decrypt reverses Encrypt. It fails if the blob was altered or belongs to another card.
func (k Keys) Decrypt(blob []byte, cardID uuid.UUID) (string, error) {
	aead, err := k.aead()
	if err != nil {
		return "", fmt.Errorf("decrypt card number: %w", err)
	}
	number, err := aead.Open(nil, nil, blob, cardID[:])
	if err != nil {
		return "", fmt.Errorf("decrypt card number: %w", err)
	}
	return string(number), nil
}

// aead generates a random 12-byte nonce on every Seal and prepends it to the output; Open reads it
// back. Callers therefore pass a nil nonce and cannot reuse one by mistake.
func (k Keys) aead() (cipher.AEAD, error) {
	block, err := aes.NewCipher(k.enc)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// Index is the blind index of a number: equal numbers give equal values, and without the key
// nobody can compute one.
func (k Keys) Index(number string) []byte {
	return mac(k.index, number)
}

// CVV derives the 3-digit code from the number and expiry. It is recomputed on demand, never stored.
func (k Keys) CVV(number string, expiryMonth, expiryYear int) string {
	sum := mac(k.cvv, fmt.Sprintf("%s|%02d|%04d", number, expiryMonth, expiryYear))
	return fmt.Sprintf("%03d", binary.BigEndian.Uint32(sum[:4])%1000)
}

// EqualCVV compares in constant time, so response timing does not reveal how many digits matched.
func EqualCVV(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func mac(key []byte, message string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(message))
	return h.Sum(nil)
}
