package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type Config struct {
	DatabaseURL      string
	KafkaBrokers     []string
	AppPort          string
	DailyTransferCap decimal.Decimal
	SystemAccountID  uuid.UUID
	HoldTTL          time.Duration

	ReconciliationEnabled  bool
	ReconciliationInterval time.Duration
}

func Load() (*Config, error) {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}

	brokers := os.Getenv("KAFKA_BROKERS")
	if brokers == "" {
		return nil, fmt.Errorf("KAFKA_BROKERS is required")
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8081"
	}

	capStr := os.Getenv("DAILY_TRANSFER_CAP")
	if capStr == "" {
		capStr = "100000.00"
	}
	dailyCap, err := decimal.NewFromString(capStr)
	if err != nil {
		return nil, fmt.Errorf("invalid DAILY_TRANSFER_CAP %q: %w", capStr, err)
	}

	systemAccountIDStr := os.Getenv("SYSTEM_ACCOUNT_ID")
	if systemAccountIDStr == "" {
		systemAccountIDStr = "00000000-0000-0000-0000-000000000001"
	}
	systemAccountID, err := uuid.Parse(systemAccountIDStr)
	if err != nil {
		return nil, fmt.Errorf("invalid SYSTEM_ACCOUNT_ID %q: %w", systemAccountIDStr, err)
	}

	reconEnabledStr := os.Getenv("RECONCILIATION_ENABLED")
	if reconEnabledStr == "" {
		reconEnabledStr = "true"
	}
	reconEnabled, err := strconv.ParseBool(reconEnabledStr)
	if err != nil {
		return nil, fmt.Errorf("invalid RECONCILIATION_ENABLED %q: %w", reconEnabledStr, err)
	}

	reconIntervalStr := os.Getenv("RECONCILIATION_INTERVAL")
	if reconIntervalStr == "" {
		reconIntervalStr = "1h"
	}
	reconInterval, err := time.ParseDuration(reconIntervalStr)
	if err != nil {
		return nil, fmt.Errorf("invalid RECONCILIATION_INTERVAL %q: %w", reconIntervalStr, err)
	}
	if reconInterval <= 0 {
		return nil, fmt.Errorf("invalid RECONCILIATION_INTERVAL %q: must be positive", reconIntervalStr)
	}

	holdTTLStr := os.Getenv("HOLD_TTL")
	if holdTTLStr == "" {
		holdTTLStr = "168h"
	}
	holdTTL, err := time.ParseDuration(holdTTLStr)
	if err != nil {
		return nil, fmt.Errorf("invalid HOLD_TTL %q: %w", holdTTLStr, err)
	}
	if holdTTL <= 0 {
		return nil, fmt.Errorf("invalid HOLD_TTL %q: must be positive", holdTTLStr)
	}

	return &Config{
		DatabaseURL:      dbURL,
		KafkaBrokers:     strings.Split(brokers, ","),
		AppPort:          ":" + port,
		DailyTransferCap: dailyCap,
		SystemAccountID:  systemAccountID,
		HoldTTL:          holdTTL,

		ReconciliationEnabled:  reconEnabled,
		ReconciliationInterval: reconInterval,
	}, nil
}
