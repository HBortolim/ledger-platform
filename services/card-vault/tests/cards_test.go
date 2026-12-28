package tests

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/HBortolim/ledger-platform/services/card-vault/internal/cardnum"
	"github.com/HBortolim/ledger-platform/services/card-vault/internal/handler"
	"github.com/HBortolim/ledger-platform/services/card-vault/internal/service"
)

func TestIssueIsIdempotent(t *testing.T) {
	e := newEnv(t)
	cardID, ownerID := uuid.New(), uuid.New()

	code, first := e.issue(t, cardID, ownerID)
	if code != http.StatusCreated {
		t.Fatalf("first issue = %d, want 201", code)
	}
	code, second := e.issue(t, cardID, ownerID)
	if code != http.StatusOK {
		t.Fatalf("replayed issue = %d, want 200", code)
	}
	if first != second {
		t.Fatalf("replay changed the card: %+v then %+v", first, second)
	}
	if len(first.Last4) != 4 {
		t.Fatalf("last4 = %q, want 4 digits", first.Last4)
	}

	if code, _ := e.issue(t, cardID, uuid.New()); code != http.StatusConflict {
		t.Fatalf("same card id, other owner = %d, want 409", code)
	}
	if code, _ := e.issue(t, uuid.New(), ownerID); code != http.StatusConflict {
		t.Fatalf("second card for the same owner = %d, want 409", code)
	}
}

func TestIssueRejectsMalformedBody(t *testing.T) {
	e := newEnv(t)
	for name, body := range map[string]any{
		"not uuids":  map[string]string{"cardId": "x", "ownerId": "y"},
		"zero uuids": map[string]string{"cardId": uuid.Nil.String(), "ownerId": uuid.Nil.String()},
		"empty":      map[string]string{},
	} {
		rec := e.doWithHeaders(http.MethodPost, "/vault/cards", "", body, map[string]string{handler.ServiceTokenHeader: testServiceToken})
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", name, rec.Code)
		}
	}
}

func TestIssuedNumberShape(t *testing.T) {
	fixed := time.Date(2026, time.December, 27, 10, 0, 0, 0, time.UTC)
	e := newEnv(t, service.WithClock(func() time.Time { return fixed }))

	_, _, card := e.newCard(t)

	if len(card.Number) != 16 || !cardnum.HasIssuerPrefix(card.Number) || !cardnum.Luhn(card.Number) {
		t.Fatalf("number %q is not a 16-digit, 999999-prefixed, Luhn-valid number", card.Number)
	}
	// Valid through the end of the month, three years after issue.
	if card.ExpiryMonth != 12 || card.ExpiryYear != 2029 {
		t.Fatalf("expiry = %02d/%d, want 12/2029", card.ExpiryMonth, card.ExpiryYear)
	}
	if len(card.CVV) != 3 {
		t.Fatalf("cvv = %q, want 3 digits", card.CVV)
	}
}

func TestStoredRowHasNoPlaintext(t *testing.T) {
	e := newEnv(t)
	cardID, _, card := e.newCard(t)
	ctx := context.Background()

	conn, err := pgx.Connect(ctx, e.db.ownerDSN())
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()

	var ciphertext, index []byte
	var last4 string
	if err := conn.QueryRow(ctx,
		"SELECT number_ciphertext, number_index, last4 FROM vault_db.cards WHERE card_id = $1", cardID,
	).Scan(&ciphertext, &index, &last4); err != nil {
		t.Fatalf("read row: %v", err)
	}
	if bytes.Contains(ciphertext, []byte(card.Number)) || bytes.Contains(index, []byte(card.Number)) {
		t.Fatal("the plaintext number is in the stored row")
	}
	if last4 != card.Number[12:] {
		t.Fatalf("last4 = %q, want %q", last4, card.Number[12:])
	}

	// The whole row, as text, holds neither the number nor the CVV label.
	var rowText string
	if err := conn.QueryRow(ctx, "SELECT c::text FROM vault_db.cards c WHERE card_id = $1", cardID).Scan(&rowText); err != nil {
		t.Fatalf("read row text: %v", err)
	}
	if strings.Contains(rowText, card.Number) {
		t.Fatal("the number appears in the row text")
	}

	var cvvColumns int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = 'vault_db' AND (column_name ILIKE '%cvv%' OR column_name ILIKE '%cvc%')`).Scan(&cvvColumns); err != nil {
		t.Fatalf("read columns: %v", err)
	}
	if cvvColumns != 0 {
		t.Fatalf("vault_db has %d CVV columns, want none", cvvColumns)
	}
}

func TestRevealOwnerOnly(t *testing.T) {
	e := newEnv(t)
	cardID, ownerID, _ := e.newCard(t)
	path := "/vault/cards/" + cardID.String() + "/reveal"

	t.Run("the owner sees the card and must not cache it", func(t *testing.T) {
		rec := e.do(http.MethodGet, path, e.token(t, ownerID, "user"), nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Fatalf("Cache-Control = %q, want no-store", got)
		}
	})
	t.Run("another user gets 404, like an unknown card", func(t *testing.T) {
		other := e.do(http.MethodGet, path, e.token(t, uuid.New(), "user"), nil)
		unknown := e.do(http.MethodGet, "/vault/cards/"+uuid.NewString()+"/reveal", e.token(t, ownerID, "user"), nil)
		if other.Code != http.StatusNotFound || unknown.Code != http.StatusNotFound {
			t.Fatalf("statuses = %d and %d, want 404 and 404", other.Code, unknown.Code)
		}
		if other.Body.String() != unknown.Body.String() {
			t.Fatalf("bodies differ: %q vs %q", other.Body.String(), unknown.Body.String())
		}
	})
	t.Run("admin and agent are forbidden even for their own id", func(t *testing.T) {
		for _, role := range []string{"admin", "agent", ""} {
			if rec := e.do(http.MethodGet, path, e.token(t, ownerID, role), nil); rec.Code != http.StatusForbidden {
				t.Errorf("role %q: status = %d, want 403", role, rec.Code)
			}
		}
	})
	t.Run("no token or a bad token is 401", func(t *testing.T) {
		otherKeyEnv := newSigningOnly(t)
		hs256 := mustSign(t, jwt.SigningMethodHS256, e.pubPEM, ownerID, "user", time.Now().Add(time.Hour))
		cases := map[string]string{
			"missing":        "",
			"garbage":        "not-a-jwt",
			"expired":        e.tokenWith(t, ownerID, "user", time.Now().Add(-time.Minute)),
			"other key":      mustSign(t, jwt.SigningMethodRS256, otherKeyEnv, ownerID, "user", time.Now().Add(time.Hour)),
			"hs256 with pem": hs256,
		}
		for name, token := range cases {
			if rec := e.do(http.MethodGet, path, token, nil); rec.Code != http.StatusUnauthorized {
				t.Errorf("%s: status = %d, want 401", name, rec.Code)
			}
		}
	})
}

func TestRevealCVVMatchesDerivation(t *testing.T) {
	e := newEnv(t)
	cardID, ownerID, first := e.newCard(t)

	_, second := e.reveal(t, cardID, e.token(t, ownerID, "user"))
	if first.CVV != second.CVV || first.Number != second.Number {
		t.Fatalf("two reveals differ: %+v and %+v", first, second)
	}
	if want := e.keys.CVV(first.Number, first.ExpiryMonth, first.ExpiryYear); first.CVV != want {
		t.Fatalf("cvv = %q, want the derived %q", first.CVV, want)
	}
}

func TestHealthRoutes(t *testing.T) {
	e := newEnv(t)
	for _, path := range []string{"/health/live", "/health/ready"} {
		if rec := e.do(http.MethodGet, path, "", nil); rec.Code != http.StatusOK {
			t.Errorf("%s = %d, want 200", path, rec.Code)
		}
	}
}

// Issuing is for the Wallet Service only. Without the shared secret nobody can claim an owner id
// (one card per owner) or fill the table.
func TestIssueRequiresServiceToken(t *testing.T) {
	e := newEnv(t)
	body := map[string]string{"cardId": uuid.NewString(), "ownerId": uuid.NewString()}

	cases := map[string]map[string]string{
		"no header":    nil,
		"wrong secret": {handler.ServiceTokenHeader: "wrong-secret-wrong-secret-wrong-secret"},
		"empty secret": {handler.ServiceTokenHeader: ""},
		"user jwt":     {"Authorization": "Bearer " + e.token(t, uuid.New(), "admin")},
	}
	for name, headers := range cases {
		if rec := e.doWithHeaders(http.MethodPost, "/vault/cards", "", body, headers); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: status = %d, want 401", name, rec.Code)
		}
	}
	if rec := e.doWithHeaders(http.MethodPost, "/vault/cards", "", body,
		map[string]string{handler.ServiceTokenHeader: testServiceToken}); rec.Code != http.StatusCreated {
		t.Errorf("with the secret: status = %d, want 201", rec.Code)
	}
}
