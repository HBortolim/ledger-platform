package tests

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ory/dockertest/v3"

	"github.com/HBortolim/ledger-platform/services/card-vault/internal/auth"
	"github.com/HBortolim/ledger-platform/services/card-vault/internal/handler"
	"github.com/HBortolim/ledger-platform/services/card-vault/internal/repository"
	"github.com/HBortolim/ledger-platform/services/card-vault/internal/service"
	"github.com/HBortolim/ledger-platform/services/card-vault/internal/vaultcrypto"
)

// database is a throwaway Postgres with the vault's migrations applied.
type database struct {
	port string
}

func (d database) dsn(user, password string) string {
	return fmt.Sprintf("postgres://%s:%s@localhost:%s/ledger?sslmode=disable", user, password, d.port)
}

func (d database) ownerDSN() string { return d.dsn("ledger", "ledger") }

func startPostgres(t *testing.T) database {
	t.Helper()
	pool, err := dockertest.NewPool("")
	if err != nil {
		t.Fatalf("could not connect to docker: %v", err)
	}
	resource, err := pool.Run("postgres", "19-alpine", []string{
		"POSTGRES_USER=ledger", "POSTGRES_PASSWORD=ledger", "POSTGRES_DB=ledger",
	})
	if err != nil {
		t.Fatalf("could not start postgres container: %v", err)
	}
	t.Cleanup(func() {
		if err := pool.Purge(resource); err != nil {
			t.Logf("could not purge postgres container: %v", err)
		}
	})
	db := database{port: resource.GetPort("5432/tcp")}
	ctx := context.Background()
	if err := pool.Retry(func() error {
		conn, err := pgx.Connect(ctx, db.ownerDSN())
		if err != nil {
			return err
		}
		defer func() { _ = conn.Close(ctx) }()
		return conn.Ping(ctx)
	}); err != nil {
		t.Fatalf("postgres never became ready: %v", err)
	}
	return db
}

func migrateUp(t *testing.T, db database, dir, table string) {
	t.Helper()
	m, err := migrate.New("file://"+dir, db.ownerDSN()+"&x-migrations-table="+table)
	if err != nil {
		t.Fatalf("could not init migrate for %s: %v", dir, err)
	}
	if err := m.Up(); err != nil {
		t.Fatalf("migrations in %s failed: %v", dir, err)
	}
}

func setupVaultDB(t *testing.T) database {
	t.Helper()
	db := startPostgres(t)
	migrateUp(t, db, "../migrations", "vault_schema_migrations")
	return db
}

// env is the vault wired as in production, driven through its HTTP handler.
type env struct {
	db     database
	router http.Handler
	keys   vaultcrypto.Keys
	priv   *rsa.PrivateKey
	pubPEM []byte
	logs   *syncBuffer
}

const testServiceToken = "test-service-token-0123456789-abcdef"

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func randomKey() string {
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		panic(err)
	}
	return base64.StdEncoding.EncodeToString(k)
}

func newEnv(t *testing.T, opts ...service.Option) *env {
	t.Helper()
	db := setupVaultDB(t)

	pool, err := pgxpool.New(context.Background(), db.dsn("vault_app", "vault_app"))
	if err != nil {
		t.Fatalf("could not open vault pool: %v", err)
	}
	t.Cleanup(pool.Close)

	keyEnv := map[string]string{"VAULT_ENC_KEY": randomKey(), "VAULT_INDEX_KEY": randomKey(), "VAULT_CVV_KEY": randomKey()}
	keys, err := vaultcrypto.LoadKeys(func(k string) string { return keyEnv[k] })
	if err != nil {
		t.Fatalf("keys: %v", err)
	}

	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa key: %v", err)
	}
	der, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		t.Fatalf("marshal public key: %v", err)
	}
	pubPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	verifier, err := auth.NewVerifierFromPEM(pubPEM)
	if err != nil {
		t.Fatalf("verifier: %v", err)
	}

	logs := &syncBuffer{}
	log := slog.New(slog.NewJSONHandler(logs, nil))
	svc := service.NewCardService(repository.NewCardRepository(pool), keys, log, opts...)
	router := handler.NewRouter(pool, handler.NewCardHandler(svc, log), verifier, testServiceToken, log)

	return &env{db: db, router: router, keys: keys, priv: priv, pubPEM: pubPEM, logs: logs}
}

func (e *env) token(t *testing.T, userID uuid.UUID, role string) string {
	t.Helper()
	return e.tokenWith(t, userID, role, time.Now().Add(time.Hour))
}

func (e *env) tokenWith(t *testing.T, userID uuid.UUID, role string, exp time.Time) string {
	t.Helper()
	claims := jwt.MapClaims{"sub": userID.String(), "role": role, "exp": exp.Unix()}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(e.priv)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return signed
}

func (e *env) do(method, path, token string, body any) *httptest.ResponseRecorder {
	return e.doWithHeaders(method, path, token, body, nil)
}

func (e *env) doWithHeaders(method, path, token string, body any, headers map[string]string) *httptest.ResponseRecorder {
	var reader *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec
}

type issued struct {
	CardID      uuid.UUID `json:"cardId"`
	Last4       string    `json:"last4"`
	ExpiryMonth int       `json:"expiryMonth"`
	ExpiryYear  int       `json:"expiryYear"`
}

type revealed struct {
	Number      string `json:"number"`
	ExpiryMonth int    `json:"expiryMonth"`
	ExpiryYear  int    `json:"expiryYear"`
	CVV         string `json:"cvv"`
}

func (e *env) issue(t *testing.T, cardID, ownerID uuid.UUID) (int, issued) {
	t.Helper()
	rec := e.doWithHeaders(http.MethodPost, "/vault/cards", "",
		map[string]string{"cardId": cardID.String(), "ownerId": ownerID.String()},
		map[string]string{handler.ServiceTokenHeader: testServiceToken})
	var out issued
	if rec.Code == http.StatusOK || rec.Code == http.StatusCreated {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode issue response: %v; body: %s", err, rec.Body.String())
		}
	}
	return rec.Code, out
}

func (e *env) reveal(t *testing.T, cardID uuid.UUID, token string) (int, revealed) {
	t.Helper()
	rec := e.do(http.MethodGet, "/vault/cards/"+cardID.String()+"/reveal", token, nil)
	var out revealed
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode reveal response: %v; body: %s", err, rec.Body.String())
		}
	}
	return rec.Code, out
}

// newCard issues a card for a fresh owner and reveals it, returning everything a test needs.
func (e *env) newCard(t *testing.T) (cardID, ownerID uuid.UUID, card revealed) {
	t.Helper()
	cardID, ownerID = uuid.New(), uuid.New()
	if code, _ := e.issue(t, cardID, ownerID); code != http.StatusCreated {
		t.Fatalf("issue = %d, want 201", code)
	}
	code, card := e.reveal(t, cardID, e.token(t, ownerID, "user"))
	if code != http.StatusOK {
		t.Fatalf("reveal = %d, want 200", code)
	}
	return cardID, ownerID, card
}

func spaced(number string) string {
	return strings.Join([]string{number[0:4], number[4:8], number[8:12], number[12:16]}, " ")
}
