// Package cardnum generates and checks card numbers. Its errors never contain a number.
package cardnum

import (
	"crypto/rand"
	"fmt"
	"io"
	"math/big"
	"strings"
)

// IssuerPrefix starts every number this vault issues, so a real card number is never accepted.
const IssuerPrefix = "999999"

// accountSpace is the count of 9-digit account parts between the issuer prefix and the check digit.
var accountSpace = big.NewInt(1_000_000_000)

// Luhn reports whether number is all digits and its last digit is a valid checksum of the others.
func Luhn(number string) bool {
	if number == "" {
		return false
	}
	sum := 0
	double := false
	for i := len(number) - 1; i >= 0; i-- {
		if !isDigit(number[i]) {
			return false
		}
		d := int(number[i] - '0')
		if double {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return sum%10 == 0
}

// Normalize strips spaces and dashes. It returns false if any other non-digit remains.
func Normalize(input string) (string, bool) {
	digits := strings.NewReplacer(" ", "", "-", "").Replace(input)
	for i := range len(digits) {
		if !isDigit(digits[i]) {
			return "", false
		}
	}
	return digits, true
}

// HasIssuerPrefix reports whether number starts with IssuerPrefix.
func HasIssuerPrefix(number string) bool {
	return strings.HasPrefix(number, IssuerPrefix)
}

// Generate returns a 16-digit number: the issuer prefix, 9 random digits and a Luhn check digit.
// A nil reader means crypto/rand.
func Generate(r io.Reader) (string, error) {
	if r == nil {
		r = rand.Reader
	}
	account, err := rand.Int(r, accountSpace)
	if err != nil {
		return "", fmt.Errorf("generate card number: %w", err)
	}
	partial := fmt.Sprintf("%s%09d", IssuerPrefix, account)
	return partial + checkDigit(partial), nil
}

// checkDigit finds the one digit that makes partial pass the Luhn check.
func checkDigit(partial string) string {
	for _, d := range "012345678" {
		if Luhn(partial + string(d)) {
			return string(d)
		}
	}
	return "9"
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }
