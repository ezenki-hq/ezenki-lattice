package admin

import (
	"fmt"
	"net/mail"
	"strings"
)

func normalizeEmail(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	parsed, err := mail.ParseAddress(value)
	if err != nil || parsed.Address != value || strings.Count(value, "@") != 1 {
		return "", fmt.Errorf("email address is invalid")
	}
	return value, nil
}
