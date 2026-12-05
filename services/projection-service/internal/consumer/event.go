package consumer

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// ledgerPostedEvent mirrors ledgerPostedPayload in the ledger-service.
type ledgerPostedEvent struct {
	SchemaVersion   int          `json:"schemaVersion"`
	EventID         uuid.UUID    `json:"eventId"`
	EventType       string       `json:"eventType"`
	OccurredAt      time.Time    `json:"occurredAt"`
	TransactionID   uuid.UUID    `json:"transactionId"`
	TransactionType string       `json:"transactionType"`
	Entries         []entryEvent `json:"entries"`
}

type entryEvent struct {
	EntryID   uuid.UUID       `json:"entryId"`
	AccountID uuid.UUID       `json:"accountId"`
	EntryType string          `json:"entryType"`
	Amount    decimal.Decimal `json:"amount"`
	// Seq is 0 on schemaVersion 1 events; resolveSeq fills it in.
	Seq int64 `json:"seq"`
}

func decodeLedgerPostedEvent(payload []byte) (ledgerPostedEvent, error) {
	var e ledgerPostedEvent
	if err := json.Unmarshal(payload, &e); err != nil {
		return ledgerPostedEvent{}, fmt.Errorf("decode ledger posted event: %w", err)
	}
	return e, nil
}
