package envauth

import (
	"strings"
)

// BridgePasswordEnv and EnvRepoAuthors are managed by the gateway.
const (
	BridgePasswordEnv = "ACP_BRIDGE_PASSWORD"
	EnvRepoAuthors    = "GIT_REPO_AUTHORS"
)

// IsDeniedRunSandboxEnvKey reports keys that must not appear in a StartRun
// run-scoped sandbox env snapshot: secret keys (workspace credentials only),
// ApplyPasswords, mcpVars reserved keys, and manager injects
// (AGENT_PROVIDER / CONFIG_ROOT / SSH_KEY / GIT_REPOS / GIT_REPO_AUTHORS). Callers reject the whole
// start when any such key is present (no silent drop).
func IsDeniedRunSandboxEnvKey(k string) bool {
	k = strings.TrimSpace(k)
	if k == "" {
		return false
	}
	if IsSecretEnvKey(k) {
		return true
	}
	switch k {
	case // ApplyPasswords
		"ROOT_PASSWORD", BridgePasswordEnv,
		// mcpVars reserved (exact)
		"GRASP_ARTIFACT_URL", "GRASP_ARTIFACT_TOKEN",
		"GRASP_RUN_ID", "GRASP_NODE_ID",
		// platform write-backs / manager injects
		"AGENT_PROVIDER", "CONFIG_ROOT", "SSH_KEY", "GIT_REPOS", EnvRepoAuthors:
		return true
	}
	return strings.HasPrefix(k, "GRASP_ARTIFACT_")
}
