package services

import (
	"net/http"
	"sort"
	"strings"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/envauth"
)

const (
	EnvGitSSHPrivateKey = envauth.EnvGitSSHPrivateKey
	EnvGitSSHKnownHosts = envauth.EnvGitSSHKnownHosts
)

// RejectSecretEnvKeys fails when env declares any envauth.SecretEnvKeys entry:
// secrets are configured only through workspace credentials.
func RejectSecretEnvKeys(env map[string]string) error {
	var hits []string
	for k := range env {
		if envauth.IsSecretEnvKey(k) {
			hits = append(hits, strings.TrimSpace(k))
		}
	}
	if len(hits) == 0 {
		return nil
	}
	sort.Strings(hits)
	return apperr.New(http.StatusBadRequest, apperr.SecretEnvKey, "configure secrets as workspace credentials; environment variables cannot hold "+strings.Join(hits, ", "),
		map[string]any{"keys": hits})
}
