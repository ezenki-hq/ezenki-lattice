package task

import (
	"crypto/sha256"
	"encoding/base32"
	"strings"
)

func queueName(moduleKey string) string {
	sum := sha256.Sum256([]byte(moduleKey))
	return "task_" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:]))
}
