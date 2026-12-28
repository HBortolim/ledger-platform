package cardnum

import (
	"errors"
	"strings"
	"testing"
	"testing/iotest"
)

func TestLuhnKnownVectors(t *testing.T) {
	tests := []struct {
		number string
		want   bool
	}{
		{"4111111111111111", true},
		{"4111111111111112", false},
		{"9999991234567893", true},
		{"9999991234567895", false},
		{"", false},
		{"411111111111111x", false},
		{"4111 1111 1111 1111", false},
		{"４111111111111111", false}, // full-width digit: only ASCII digits count
	}
	for _, tt := range tests {
		if got := Luhn(tt.number); got != tt.want {
			t.Errorf("Luhn(%q) = %v, want %v", tt.number, got, tt.want)
		}
	}
}

func TestGenerateAlwaysValid(t *testing.T) {
	seen := make(map[string]bool)
	for range 1000 {
		number, err := Generate(nil)
		if err != nil {
			t.Fatalf("Generate() error = %v", err)
		}
		if len(number) != 16 {
			t.Fatalf("Generate() = %q, want 16 digits", number)
		}
		if !HasIssuerPrefix(number) {
			t.Fatalf("Generate() = %q, want prefix %s", number, IssuerPrefix)
		}
		if !Luhn(number) {
			t.Fatalf("Generate() = %q, fails the Luhn check", number)
		}
		seen[number] = true
	}
	if len(seen) < 2 {
		t.Error("Generate() returned the same number 1000 times")
	}
}

func TestGenerateKeepsLeadingZeros(t *testing.T) {
	number, err := Generate(strings.NewReader(strings.Repeat("\x00", 64)))
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if want := "9999990000000006"; number != want {
		t.Errorf("Generate(zeros) = %q, want %q", number, want)
	}
}

func TestGenerateReportsReaderFailure(t *testing.T) {
	cause := errors.New("no entropy")
	number, err := Generate(iotest.ErrReader(cause))
	if !errors.Is(err, cause) {
		t.Errorf("Generate() error = %v, want it to wrap %v", err, cause)
	}
	if number != "" {
		t.Errorf("Generate() = %q on failure, want empty", number)
	}
}

func TestNormalize(t *testing.T) {
	tests := []struct {
		input string
		want  string
		ok    bool
	}{
		{"9999 9912-3456 7895", "9999991234567895", true},
		{"9999991234567895", "9999991234567895", true},
		{"9999x", "", false},
		{"9999\t9912", "", false},
		{"９999", "", false},
	}
	for _, tt := range tests {
		got, ok := Normalize(tt.input)
		if got != tt.want || ok != tt.ok {
			t.Errorf("Normalize(%q) = (%q, %v), want (%q, %v)", tt.input, got, ok, tt.want, tt.ok)
		}
	}
}

func TestHasIssuerPrefix(t *testing.T) {
	for number, want := range map[string]bool{
		"9999991234567893": true,
		"4111111111111111": false,
		"99999":            false,
		"":                 false,
	} {
		if got := HasIssuerPrefix(number); got != want {
			t.Errorf("HasIssuerPrefix(%q) = %v, want %v", number, got, want)
		}
	}
}
