// Package settings owns identity deployment options and their environment overrides.
package settings

import (
	"time"

	"github.com/cocofhu/grasp/internal/config/source"
)

// AuthConfig controls the lifetime of database-backed login sessions.
type AuthConfig struct {
	SessionTTL string `yaml:"session_ttl"`
}

// SessionTTLDuration returns the fixed session lifetime (default 7 days).
func (a AuthConfig) SessionTTLDuration() time.Duration {
	if d := source.Duration(a.SessionTTL, 0); d > 0 {
		return d
	}
	return 7 * 24 * time.Hour
}

func (a *AuthConfig) ApplyEnv(env source.Env) {
	if v := env("GRASP_AUTH_SESSION_TTL"); v != "" {
		a.SessionTTL = v
	}
}
