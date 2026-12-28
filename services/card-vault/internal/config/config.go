package config

import (
	"fmt"
	"os"

	"github.com/HBortolim/ledger-platform/services/card-vault/internal/vaultcrypto"
)

type Config struct {
	DatabaseURL      string
	JWTPublicKeyPath string
	AppPort          string
	Keys             vaultcrypto.Keys
}

// Load refuses to start without the three keys: a vault that cannot encrypt must not accept cards.
func Load() (*Config, error) {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}
	keyPath := os.Getenv("JWT_PUBLIC_KEY_PATH")
	if keyPath == "" {
		return nil, fmt.Errorf("JWT_PUBLIC_KEY_PATH is required")
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8083"
	}
	keys, err := vaultcrypto.LoadKeys(os.Getenv)
	if err != nil {
		return nil, err
	}
	return &Config{DatabaseURL: dbURL, JWTPublicKeyPath: keyPath, AppPort: ":" + port, Keys: keys}, nil
}
