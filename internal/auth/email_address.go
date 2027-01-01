package auth

import (
	"net/mail"
	"strings"
)

const maxEmailLength = 254

// NormalizeEmail returns the email in lower case without spaces around it, so one address always has one hash.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// IsValidEmail reports whether a normalized email is one plain address, without a name or angle brackets.
func IsValidEmail(email string) bool {
	address, err := mail.ParseAddress(email)
	return err == nil && address.Address == email && len(email) <= maxEmailLength
}
