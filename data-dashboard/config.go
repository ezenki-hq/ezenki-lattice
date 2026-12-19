package datadashboard

import (
	"crypto/rand"
	"fmt"
	"regexp"
)

// Config configures the optional data explorer component.
type Config struct {
	DataModuleKey       string
	PermissionNamespace string
	RecordKeySecret     []byte
}

var namespacePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

func normalizeConfig(config Config) (Config, error) {
	if config.PermissionNamespace == "" {
		config.PermissionNamespace = "data-dashboard"
	}
	if !namespacePattern.MatchString(config.PermissionNamespace) {
		return Config{}, fmt.Errorf("invalid PermissionNamespace %q", config.PermissionNamespace)
	}
	if len(config.RecordKeySecret) != 0 && len(config.RecordKeySecret) != 32 {
		return Config{}, fmt.Errorf("RecordKeySecret must be exactly 32 bytes")
	}
	if len(config.RecordKeySecret) == 0 {
		config.RecordKeySecret = make([]byte, 32)
		if _, err := rand.Read(config.RecordKeySecret); err != nil {
			return Config{}, fmt.Errorf("generate record key secret: %w", err)
		}
	} else {
		config.RecordKeySecret = append([]byte(nil), config.RecordKeySecret...)
	}
	return config, nil
}
