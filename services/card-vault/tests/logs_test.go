package tests

import (
	"net/http"
	"strings"
	"testing"
)

// Everything the vault writes to its log while issuing and revealing a card is searched for the
// number, the CVV and the caller's token. None may appear.
func TestLogsNeverContainNumberOrCVV(t *testing.T) {
	e := newEnv(t)
	cardID, ownerID, card := e.newCard(t)
	token := e.token(t, ownerID, "user")
	// A second reveal and a refused one also pass through the request logger.
	e.do(http.MethodGet, "/vault/cards/"+cardID.String()+"/reveal", token, nil)
	e.do(http.MethodGet, "/vault/cards/"+cardID.String()+"/reveal", "bad-token", nil)

	logs := e.logs.String()
	if !strings.Contains(logs, "card issued") || !strings.Contains(logs, "card revealed") {
		t.Fatalf("expected the issue and reveal events in the log, got: %s", logs)
	}
	forbidden := map[string]string{
		"number":         card.Number,
		"spaced number":  spaced(card.Number),
		"dashed number":  strings.ReplaceAll(spaced(card.Number), " ", "-"),
		"cvv json":       `"cvv":"` + card.CVV + `"`,
		"cvv assignment": "cvv=" + card.CVV,
		"bearer token":   token,
	}
	for label, secret := range forbidden {
		if strings.Contains(logs, secret) {
			t.Errorf("the log contains the %s", label)
		}
	}
	if !strings.Contains(logs, card.Number[12:]) {
		t.Errorf("expected the last four digits in the issue log line")
	}
}
