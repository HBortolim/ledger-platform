package vaultcrypto

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const testNumber = "9999991234567893"

func encodedKey(fill byte, size int) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{fill}, size))
}

func validEnv() map[string]string {
	return map[string]string{
		"VAULT_ENC_KEY":   encodedKey(1, 32),
		"VAULT_INDEX_KEY": encodedKey(2, 32),
		"VAULT_CVV_KEY":   encodedKey(3, 32),
	}
}

func loadKeys(t *testing.T, env map[string]string) Keys {
	t.Helper()
	keys, err := LoadKeys(func(name string) string { return env[name] })
	if err != nil {
		t.Fatalf("LoadKeys() error = %v", err)
	}
	return keys
}

func encrypt(t *testing.T, keys Keys, cardID uuid.UUID) []byte {
	t.Helper()
	blob, err := keys.Encrypt(testNumber, cardID)
	if err != nil {
		t.Fatalf("Encrypt() error = %v", err)
	}
	return blob
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	keys, cardID := loadKeys(t, validEnv()), uuid.New()

	blob := encrypt(t, keys, cardID)
	if want := 12 + len(testNumber) + 16; len(blob) != want {
		t.Errorf("len(blob) = %d, want %d (nonce, ciphertext, tag)", len(blob), want)
	}
	if bytes.Contains(blob, []byte(testNumber)) {
		t.Error("blob contains the plaintext number")
	}

	got, err := keys.Decrypt(blob, cardID)
	if err != nil {
		t.Fatalf("Decrypt() error = %v", err)
	}
	if got != testNumber {
		t.Errorf("Decrypt() = %q, want %q", got, testNumber)
	}
}

func TestEncryptIsRandomized(t *testing.T) {
	keys, cardID := loadKeys(t, validEnv()), uuid.New()

	if bytes.Equal(encrypt(t, keys, cardID), encrypt(t, keys, cardID)) {
		t.Error("two encryptions of the same number are identical, want a fresh nonce each time")
	}
}

func TestDecryptWithOtherCardIDFails(t *testing.T) {
	keys := loadKeys(t, validEnv())

	if got, err := keys.Decrypt(encrypt(t, keys, uuid.New()), uuid.New()); err == nil || got != "" {
		t.Errorf("Decrypt() with another card id = (%q, %v), want an error", got, err)
	}
}

func TestDecryptWithOtherKeyFails(t *testing.T) {
	cardID := uuid.New()
	blob := encrypt(t, loadKeys(t, validEnv()), cardID)

	env := validEnv()
	env["VAULT_ENC_KEY"] = encodedKey(9, 32)
	if got, err := loadKeys(t, env).Decrypt(blob, cardID); err == nil || got != "" {
		t.Errorf("Decrypt() with another key = (%q, %v), want an error", got, err)
	}
}

func TestDecryptTamperedFails(t *testing.T) {
	keys, cardID := loadKeys(t, validEnv()), uuid.New()
	blob := encrypt(t, keys, cardID)

	for i := range blob { // nonce, ciphertext and tag are all authenticated
		tampered := bytes.Clone(blob)
		tampered[i] ^= 1
		if got, err := keys.Decrypt(tampered, cardID); err == nil || got != "" {
			t.Errorf("Decrypt() with byte %d flipped = (%q, %v), want an error", i, got, err)
		}
	}
	for _, size := range []int{0, 5, 12, len(blob) - 1} {
		if got, err := keys.Decrypt(blob[:size], cardID); err == nil || got != "" {
			t.Errorf("Decrypt() of %d bytes = (%q, %v), want an error", size, got, err)
		}
	}
}

func TestIndexIsDeterministicAndKeyed(t *testing.T) {
	keys := loadKeys(t, validEnv())

	// Computed outside Go: a changed derivation would orphan every stored card.
	const want = "a142c215b0986d276da503ebdc87db5c11ac5bedcfd10543f3f1e1fd4785b0c1"
	index := keys.Index(testNumber)
	if got := hex.EncodeToString(index); got != want {
		t.Errorf("Index() = %s, want %s", got, want)
	}
	if !bytes.Equal(index, keys.Index(testNumber)) {
		t.Error("Index() differs between two calls")
	}
	if bytes.Equal(index, keys.Index("4111111111111111")) {
		t.Error("Index() is equal for two different numbers")
	}

	env := validEnv()
	env["VAULT_INDEX_KEY"] = encodedKey(9, 32)
	if bytes.Equal(index, loadKeys(t, env).Index(testNumber)) {
		t.Error("Index() does not depend on the index key")
	}
}

func TestCVVShapeAndDeterminism(t *testing.T) {
	keys := loadKeys(t, validEnv())

	// Computed outside Go: a changed derivation would change the CVV of every issued card.
	for _, tt := range []struct {
		month, year int
		want        string
	}{
		{10, 2029, "024"},
		{12, 2029, "001"},
		{9, 2032, "008"},
	} {
		if got := keys.CVV(testNumber, tt.month, tt.year); got != tt.want {
			t.Errorf("CVV(%02d/%d) = %q, want %q", tt.month, tt.year, got, tt.want)
		}
	}

	base := keys.CVV(testNumber, 12, 2029)
	if again := keys.CVV(testNumber, 12, 2029); again != base {
		t.Errorf("CVV() = %q then %q, want the same value", base, again)
	}
	if keys.CVV(testNumber, 12, 2030) == base {
		t.Error("CVV() does not change with the expiry year")
	}
	if keys.CVV("4111111111111111", 12, 2029) == base {
		t.Error("CVV() does not change with the number")
	}

	shape := regexp.MustCompile(`^[0-9]{3}$`)
	for year := 2000; year < 2500; year++ {
		if got := keys.CVV(testNumber, 1, year); !shape.MatchString(got) {
			t.Fatalf("CVV(01/%d) = %q, want 3 digits", year, got)
		}
	}
}

func TestLoadKeysRejectsShortMissingAndEqualKeys(t *testing.T) {
	names := []string{"VAULT_ENC_KEY", "VAULT_INDEX_KEY", "VAULT_CVV_KEY"}
	bad := map[string]string{
		"missing":    "",
		"short":      encodedKey(7, 31),
		"long":       encodedKey(7, 33),
		"not base64": "not*base64*secret",
	}
	for _, name := range names {
		for reason, value := range bad {
			env := validEnv()
			env[name] = value
			assertRejected(t, name+" "+reason, env, name, value)
		}
	}

	for i, name := range names {
		other := names[(i+1)%len(names)]
		env := validEnv()
		env[name] = env[other]
		assertRejected(t, name+" equal to "+other, env, name, env[name])
	}
}

// assertRejected also checks that the error names the variable but never prints its value.
func assertRejected(t *testing.T, label string, env map[string]string, name, value string) {
	t.Helper()
	_, err := LoadKeys(func(n string) string { return env[n] })
	if err == nil {
		t.Errorf("%s: LoadKeys() = nil error, want an error", label)
		return
	}
	if !strings.Contains(err.Error(), name) {
		t.Errorf("%s: error %q does not name %s", label, err, name)
	}
	if value != "" && strings.Contains(err.Error(), value) {
		t.Errorf("%s: error contains the key value", label)
	}
}

func TestEqualCVV(t *testing.T) {
	for _, tt := range []struct {
		a, b string
		want bool
	}{
		{"042", "042", true},
		{"042", "043", false},
		{"042", "42", false},
		{"042", "", false},
	} {
		if got := EqualCVV(tt.a, tt.b); got != tt.want {
			t.Errorf("EqualCVV(%q, %q) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}
