package healthhttp

import (
	"fmt"
	"log/slog"
	"strings"
)

type Config struct {
	HealthModuleKey      string
	EndpointKeys         []string
	EnableModuleEndpoint bool
	Logger               *slog.Logger
}

func normalizeConfig(c Config) (Config, error) {
	seen := map[string]struct{}{}
	for _, key := range c.EndpointKeys {
		if strings.TrimSpace(key) == "" {
			return Config{}, fmt.Errorf("HTTP endpoint keys must not be blank")
		}
		if _, ok := seen[key]; ok {
			return Config{}, fmt.Errorf("duplicate HTTP endpoint key %q", key)
		}
		seen[key] = struct{}{}
	}
	c.EndpointKeys = append([]string(nil), c.EndpointKeys...)
	return c, nil
}
