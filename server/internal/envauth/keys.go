package envauth

import "strings"

const (
	EnvACPBridgeModel   = "ACP_BRIDGE_MODEL"
	EnvGitHubToken      = "GITHUB_TOKEN"
	EnvGitLabToken      = "GITLAB_TOKEN"
	EnvGitSSHPrivateKey = "GIT_SSH_PRIVATE_KEY"
	EnvGitSSHKnownHosts = "GIT_SSH_KNOWN_HOSTS"
)

// credentialEnvKeys are the secret preset keys of workspace credentials.
var credentialEnvKeys = append(workspaceToolEnvKeys, EnvGitHubToken, EnvGitLabToken, EnvGitSSHPrivateKey, EnvGitSSHKnownHosts)

// IsPlatformAuthEnvKey reports ACP provider auth keys and accepted aliases.
func IsPlatformAuthEnvKey(k string) bool {
	for _, key := range cliAuthEnvKeys {
		if k == key {
			return true
		}
	}
	return false
}

// IsSecretEnvKey reports whether k (exact name) is in SecretEnvKeys.
func IsSecretEnvKey(k string) bool {
	k = strings.TrimSpace(k)
	for _, key := range credentialEnvKeys {
		if k == key {
			return true
		}
	}
	return IsPlatformAuthEnvKey(k)
}

// IsPlatformReservedEnvKey reports env keys the platform injects into every
// sandbox (run coordinates, platform MCP endpoints/tokens, layout, passwords).
// User-managed credentials must never shadow them.
func IsPlatformReservedEnvKey(k string) bool {
	switch k {
	case "GRASP_RUN_ID", "GRASP_NODE_ID", "CONFIG_ROOT", "AGENT_PROVIDER",
		"ROOT_PASSWORD", "ACP_BRIDGE_PASSWORD":
		return true
	}
	for _, prefix := range []string{"GRASP_ARTIFACT_"} {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	return false
}

// OverlayEnv merges shared (base) and agent (overlay) env; Agent wins per key.
func OverlayEnv(shared, agent map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range shared {
		if strings.TrimSpace(k) == "" {
			continue
		}
		out[k] = v
	}
	for k, v := range agent {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		out[k] = v
	}
	return out
}

// StripSecretEnvKeys returns a copy of env without SecretEnvKeys.
func StripSecretEnvKeys(env map[string]string) map[string]string {
	out := make(map[string]string, len(env))
	for k, v := range env {
		if IsSecretEnvKey(k) {
			continue
		}
		out[k] = v
	}
	return out
}

// SecretEnvKeys lists env keys that may only be supplied by workspace
// credentials: the credential preset keys plus the CLI auth keys they map to.
// Agent env, shared Agent env, run env and platform sandbox.env never carry them.
func SecretEnvKeys() []string {
	out := make([]string, 0, len(credentialEnvKeys)+len(cliAuthEnvKeys))
	out = append(out, credentialEnvKeys...)
	return append(out, cliAuthEnvKeys...)
}
