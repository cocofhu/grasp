package sandboxgw

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/cocofhu/grasp/internal/lang"
)

var envNameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Transport credentials are transient and excluded from persistent bindings.
var transportEnv = map[string]bool{
	"SANDBOX_INJECT":         true,
	"SANDBOX_INJECT_HEADERS": true,
	"GRASP_RUNTIME_URL":      true,
	"SSH_KEY":                true,
}

// Git identity comes only from the catalog, never from spec env.
var gitCredentialEnv = map[string]bool{
	"GITHUB_TOKEN": true, "GH_TOKEN": true, "GITHUB_ENTERPRISE_TOKEN": true, "GH_ENTERPRISE_TOKEN": true,
	"GITLAB_TOKEN": true, "GLAB_TOKEN": true, "GITLAB_ACCESS_TOKEN": true, "GITHUB_URL": true, "GITLAB_URL": true,
	"GIT_SSH_PRIVATE_KEY": true, "GIT_SSH_KNOWN_HOSTS": true,
	"GIT_SSH_COMMAND": true, "GIT_SSH": true, "SSH_AUTH_SOCK": true,
}

func fingerprintKeys(env map[string]string) []string {
	keys := make([]string, 0, len(env))
	for k := range env {
		if envNameRE.MatchString(k) && !transportEnv[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

// SpecFingerprint detects configuration and Git credential changes. The
// digest encoding and HMAC namespace are persisted with existing sandboxes.
func SpecFingerprint(spec Spec) string {
	// HMAC keeps this deterministic change detector out of password-hashing
	// code paths while still making the fingerprint opaque to its inputs.
	h := hmac.New(sha256.New, []byte("grasp-reprime-spec-fingerprint-v1"))
	values := spec.runtimeEnv()
	for _, k := range fingerprintKeys(values) {
		// Default Chinese has the pre-language encoding. Credential-only specs
		// use this hash for the Git binding saved on existing Conversation sandboxes.
		if k == EnvAgentLanguage && values[k] == string(lang.Default) {
			continue
		}
		_, _ = fmt.Fprintf(h, "env\x00%s\x00%s\x00", k, values[k])
	}
	_, _ = fmt.Fprintf(h, "root\x00%s\x00", spec.ConfigRoot)
	for _, credential := range spec.GitCredentials {
		_, _ = fmt.Fprintf(h, "git\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%t\x00",
			credential.ID, credential.Name, credential.Kind, credential.Scope, credential.Secret, credential.KnownHosts, credential.Preferred)
	}
	if home := strings.TrimSpace(spec.ConfigHome); home != "" {
		err := filepath.WalkDir(home, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if !d.Type().IsRegular() {
				return nil
			}
			rel, _ := filepath.Rel(home, p)
			body, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(h, "file\x00%s\x00%d\x00", filepath.ToSlash(rel), len(body))
			_, _ = h.Write(body)
			return nil
		})
		if err != nil {
			return ""
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}
