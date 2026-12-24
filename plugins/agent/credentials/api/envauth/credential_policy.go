package envauth

import (
	"net/http"
	"sort"
	"strings"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
)

// IsGitAuthorizationEnvKey identifies global Git authentication, which is
// always excluded from Agent environments in favor of the repositories' file catalog.
func IsGitAuthorizationEnvKey(key string) bool {
	switch strings.TrimSpace(key) {
	case EnvGitHubToken, EnvGitLabToken, EnvGitSSHPrivateKey, EnvGitSSHKnownHosts,
		"GITHUB_URL", "GITLAB_URL", "GH_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "GLAB_TOKEN", "GITLAB_ACCESS_TOKEN",
		"GIT_SSH_COMMAND", "GIT_SSH", "SSH_AUTH_SOCK":
		return true
	default:
		return false
	}
}

// RejectSecretEnvKeys fails when env declares any SecretEnvKeys entry:
// secrets are configured only through installation credentials.
func RejectSecretEnvKeys(env map[string]string) error {
	var hits []string
	for k := range env {
		if IsSecretEnvKey(k) {
			hits = append(hits, strings.TrimSpace(k))
		}
	}
	if len(hits) == 0 {
		return nil
	}
	sort.Strings(hits)
	return apperr.New(http.StatusBadRequest, agentcodes.SecretEnvKey, "configure secrets as installation credentials; environment variables cannot hold "+strings.Join(hits, ", "),
		map[string]any{"keys": hits})
}
