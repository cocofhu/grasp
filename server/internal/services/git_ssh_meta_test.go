package services

import (
	"slices"
	"testing"

	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/envauth"
)

func TestRejectSecretEnvKeys(t *testing.T) {
	if err := RejectSecretEnvKeys(map[string]string{"FEATURE": "1", "GITLAB_URL": "https://gl"}); err != nil {
		t.Fatal(err)
	}
	err := RejectSecretEnvKeys(map[string]string{"GITHUB_TOKEN": "t", "CURSOR_API_KEY": "c"})
	if !hasCode(err, apperr.SecretEnvKey) || !slices.Equal(err.(*apperr.Error).Params["keys"].([]string), []string{"CURSOR_API_KEY", "GITHUB_TOKEN"}) {
		t.Fatalf("err=%v", err)
	}
}

func TestAgentSaveRejectsSecretEnvKeys(t *testing.T) {
	svc := NewAgentService(t.TempDir())
	for _, k := range envauth.SecretEnvKeys() {
		err := svc.Save(Agent{AcpBackend: clicatalog.BackendCursor, Name: "secret-agent", Env: map[string]string{k: "x"}})
		if !hasCode(err, apperr.SecretEnvKey) {
			t.Fatalf("%s: err=%v", k, err)
		}
	}
	if err := svc.Save(Agent{AcpBackend: clicatalog.BackendCursor, Name: "secret-agent", Env: map[string]string{"GITLAB_URL": "https://gl"}}); err != nil {
		t.Fatal(err)
	}
}

func TestSharedAgentSaveRejectsSecretEnvKeys(t *testing.T) {
	svc := NewSharedAgentService(t.TempDir())
	for _, k := range []string{EnvGitSSHKnownHosts, "GITLAB_TOKEN", "GRASP_CLAUDE_API_KEY", "ACP_DEEPSEEK_API_KEY", "ACP_DEEPSEEK_HARNESS_API_KEY"} {
		err := svc.Save(SharedAgentConfig{Env: map[string]string{k: "h"}})
		if !hasCode(err, apperr.SecretEnvKey) {
			t.Fatalf("%s: err=%v", k, err)
		}
	}
}
