//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	// The compose stack seeds these users with DEMO_PASSWORD (docker-compose.yml).
	demoPassword = "demo-password"
	anaEmail     = "ana@example.com"
	adminEmail   = "admin@example.com"
	// voltElectronics is a seeded merchant (wallet_db.merchants).
	voltElectronics = "20000000-0000-0000-0000-000000000001"
)

// login signs in through POST /auth/login, as a user of the platform would.
func login(t *testing.T, email string) string {
	t.Helper()
	body := fmt.Sprintf(`{"email":%q,"password":%q}`, email, demoPassword)
	resp, respBody := postWithKey(t, walletBaseURL+"/auth/login", "", "", body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /auth/login = %d, want 200; body: %s", resp.StatusCode, respBody)
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal([]byte(respBody), &out); err != nil || out.Token == "" {
		t.Fatalf("login response has no token: %s", respBody)
	}
	return out.Token
}

type cardDetails struct {
	CardID    string  `json:"cardId"`
	Owed      float64 `json:"owed"`
	Held      float64 `json:"held"`
	Available float64 `json:"available"`
}

func getCard(t *testing.T, token, cardID string) cardDetails {
	t.Helper()
	resp := doRequest(t, http.MethodGet, walletBaseURL+"/cards/"+cardID, token, "")
	defer resp.Body.Close()
	body := readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /cards/%s = %d, want 200; body: %s", cardID, resp.StatusCode, body)
	}
	var card cardDetails
	if err := json.Unmarshal([]byte(body), &card); err != nil {
		t.Fatalf("decode card: %v; body: %s", err, body)
	}
	return card
}

// adminPost is a POST to the Wallet Service's admin simulator with a fresh Idempotency-Key.
func adminPost(t *testing.T, token, path, body string, want int) map[string]any {
	t.Helper()
	resp, respBody := postWithKey(t, walletBaseURL+path, token, uuid.New().String(), body)
	if resp.StatusCode != want {
		t.Fatalf("POST %s = %d, want %d; body: %s", path, resp.StatusCode, want, respBody)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(respBody), &out); err != nil {
		t.Fatalf("decode %s response: %v; body: %s", path, err, respBody)
	}
	return out
}

// projectedBalance reads what the projection holds for an account. The projection keeps one row
// per account, whatever its type (that is the claim under test). A missing row counts as zero.
func projectedBalance(t *testing.T, accountID string) float64 {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), ownerDSN)
	if err != nil {
		t.Fatalf("connect as owner: %v", err)
	}
	defer conn.Close(context.Background())
	var balance float64
	err = conn.QueryRow(context.Background(),
		`SELECT balance::float8 FROM projection_db.wallet_balances WHERE wallet_id = $1`, accountID).Scan(&balance)
	if err == pgx.ErrNoRows {
		return 0
	}
	if err != nil {
		t.Fatalf("read projected balance: %v", err)
	}
	return balance
}

// waitProjected polls the projection for up to 5 s (the NFR-CONS-2 SLO) until it holds want.
func waitProjected(t *testing.T, accountID string, want float64) float64 {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	last := projectedBalance(t, accountID)
	for last != want && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
		last = projectedBalance(t, accountID)
	}
	return last
}

// TestCardPurchaseEndToEnd covers the phase 1 story: a user logs in and gets a card, a merchant
// authorizes, captures and partly refunds a purchase, and every service agrees on the result.
func TestCardPurchaseEndToEnd(t *testing.T) {
	anaToken := login(t, anaEmail)
	adminToken := login(t, adminEmail)

	// POST /cards is idempotent per user: Ana may already have a card from an earlier run, and
	// then it carries that run's balance. Take what is owed now as the starting point.
	resp, body := postWithKey(t, walletBaseURL+"/cards", anaToken, "", "")
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /cards = %d, want 201 or 200; body: %s", resp.StatusCode, body)
	}
	var created struct {
		CardID string `json:"cardId"`
	}
	if err := json.Unmarshal([]byte(body), &created); err != nil || created.CardID == "" {
		t.Fatalf("decode card creation: %v; body: %s", err, body)
	}
	cardID := created.CardID

	before := getCard(t, anaToken, cardID)
	cardBefore := projectedBalance(t, cardID)
	merchantBefore := projectedBalance(t, voltElectronics)

	// Authorize 80.00: the credit is held, nothing is owed yet.
	auth := adminPost(t, adminToken, "/admin/card-authorizations",
		fmt.Sprintf(`{"cardId":%q,"merchantId":%q,"amount":"80.00"}`, cardID, voltElectronics), http.StatusCreated)
	authorizationID, _ := auth["authorizationId"].(string)
	if authorizationID == "" || auth["status"] != "AUTHORIZED" {
		t.Fatalf("authorize response = %v", auth)
	}
	held := getCard(t, anaToken, cardID)
	if held.Held != before.Held+80.00 || held.Available != before.Available-80.00 || held.Owed != before.Owed {
		t.Errorf("after authorize: %+v, want held +80.00, available -80.00, owed unchanged from %+v", held, before)
	}

	// Capture it: the 80.00 is now owed and the hold is gone.
	capture := adminPost(t, adminToken, "/admin/card-authorizations/"+authorizationID+"/capture",
		`{"amount":"80.00"}`, http.StatusCreated)
	captureID, _ := capture["transactionId"].(string)
	if captureID == "" || capture["status"] != "CAPTURED" {
		t.Fatalf("capture response = %v", capture)
	}
	captured := getCard(t, anaToken, cardID)
	if captured.Owed != before.Owed+80.00 || captured.Held != before.Held {
		t.Errorf("after capture: %+v, want owed %.2f and held %.2f", captured, before.Owed+80.00, before.Held)
	}

	// Refund 30.00 of it: 50.00 is still owed.
	refund := adminPost(t, adminToken, "/admin/card-captures/"+captureID+"/refunds",
		`{"amount":"30.00"}`, http.StatusCreated)
	if refund["status"] != "REFUNDED" {
		t.Fatalf("refund response = %v", refund)
	}
	refunded := getCard(t, anaToken, cardID)
	if refunded.Owed != before.Owed+50.00 {
		t.Errorf("after refund: owed = %.2f, want %.2f", refunded.Owed, before.Owed+50.00)
	}

	// The projection catches up within the 5 s SLO: the card is 50.00 further into debt and the
	// merchant holds 50.00 more.
	wantCard := cardBefore - 50.00
	if got := waitProjected(t, cardID, wantCard); got != wantCard {
		t.Errorf("projected card balance = %.2f, want %.2f within 5s", got, wantCard)
	}
	wantMerchant := merchantBefore + 50.00
	if got := waitProjected(t, voltElectronics, wantMerchant); got != wantMerchant {
		t.Errorf("projected merchant balance = %.2f, want %.2f within 5s", got, wantMerchant)
	}

	// The ledger agrees with itself: no account below its minimum, every capture matches its hold.
	status, report := runReconciliation(t)
	for i := 0; status == http.StatusConflict && i < 10; i++ {
		time.Sleep(time.Second)
		status, report = runReconciliation(t)
	}
	if status != http.StatusOK {
		t.Fatalf("POST /admin/reconciliation/run = %d, want 200", status)
	}
	if !report.BelowMinimum.Clean || !report.CaptureMismatch.Clean {
		t.Errorf("reconciliation found drift on cards: belowMinimum=%+v captureMismatch=%+v",
			report.BelowMinimum, report.CaptureMismatch)
	}
	if !report.Clean {
		t.Errorf("reconciliation is not clean: %+v", report)
	}
}
