//go:build e2e

package e2e

import (
	"encoding/json"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// serviceLogs returns every line a service has written to stdout and stderr.
func serviceLogs(t *testing.T, service string) []string {
	t.Helper()
	cmd := exec.Command("docker", "compose", "logs", "--no-log-prefix", "--no-color", service)
	cmd.Dir = "../.."
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("docker compose logs %s: %v", service, err)
	}
	return strings.Split(strings.TrimRight(string(out), "\n"), "\n")
}

type logRecord struct {
	Msg     string `json:"msg"`
	TraceID string `json:"trace_id"`
}

// TestE2E_LogsAreJSONAndFollowATransfer covers NFR-OBS-1 and NFR-OBS-2: every line a service writes is a JSON
// record, and one transfer can be followed by its trace_id through all three services' logs.
func TestE2E_LogsAreJSONAndFollowATransfer(t *testing.T) {
	userID := uuid.New()
	token := signJWT(t, userID, "user")
	source := newWallet(t, token, userID)
	destination := newWallet(t, token, uuid.New())
	seedDeposit(t, source, "10.00")

	resp, body := postTransfer(t, token, uuid.New().String(), source, destination, "1.00")
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /transfers = %d, want 201; body: %s", resp.StatusCode, body)
	}
	var created struct {
		TransferID string `json:"transferId"`
	}
	if err := json.Unmarshal([]byte(body), &created); err != nil {
		t.Fatalf("decode transfer response: %v", err)
	}
	pollBalance(t, token, destination, 1.00)
	time.Sleep(time.Second) // let the container log driver catch up

	logs := map[string][]logRecord{}
	for _, service := range []string{"wallet-service", "ledger-service", "projection-service"} {
		bad := 0
		for _, line := range serviceLogs(t, service) {
			var record logRecord
			if err := json.Unmarshal([]byte(line), &record); err != nil {
				if bad++; bad <= 3 {
					t.Errorf("%s wrote a line that is not JSON: %.160q", service, line)
				}
				continue
			}
			logs[service] = append(logs[service], record)
		}
		if bad > 0 {
			t.Errorf("%s: %d lines are not JSON", service, bad)
		}
	}

	var traceID string
	for _, record := range logs["wallet-service"] {
		if record.Msg == "Transfer completed: "+created.TransferID {
			traceID = record.TraceID
		}
	}
	if traceID == "" {
		t.Fatalf("wallet-service logged no completion line with a trace_id for transfer %s", created.TransferID)
	}
	for _, service := range []string{"ledger-service", "projection-service"} {
		found := false
		for _, record := range logs[service] {
			found = found || record.TraceID == traceID
		}
		if !found {
			t.Errorf("%s has no log line with trace_id %s", service, traceID)
		}
	}
}
