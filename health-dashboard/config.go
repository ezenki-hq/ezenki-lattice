package healthdashboard

import (
	"fmt"
	"regexp"
)

type Config struct{ HealthModuleKey, PermissionNamespace string }

var namespacePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

func normalizeConfig(c Config) (Config, error) {
	if c.PermissionNamespace == "" {
		c.PermissionNamespace = "health-dashboard"
	}
	if !namespacePattern.MatchString(c.PermissionNamespace) {
		return Config{}, fmt.Errorf("invalid PermissionNamespace %q", c.PermissionNamespace)
	}
	return c, nil
}
