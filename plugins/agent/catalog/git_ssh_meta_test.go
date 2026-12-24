package agentcatalog_test

import (
	"slices"
	"testing"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	agentcodes "github.com/cocofhu/grasp/plugins/agent/api/errcodes"
	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
)

func TestRejectSecretEnvKeys(t *testing.T) {
	if err := envauth.RejectSecretEnvKeys(map[string]string{"FEATURE": "1", "GITLAB_URL": "https://gl"}); err != nil {
		t.Fatal(err)
	}
	err := envauth.RejectSecretEnvKeys(map[string]string{"GITHUB_TOKEN": "t", "CURSOR_API_KEY": "c"})
	if !hasCode(err, agentcodes.SecretEnvKey) || !slices.Equal(err.(*apperr.Error).Params["keys"].([]string), []string{"CURSOR_API_KEY", "GITHUB_TOKEN"}) {
		t.Fatalf("err=%v", err)
	}
}

func TestAgentSaveRejectsSecretEnvKeys(t *testing.T) {
	svc := agentcatalogtest.New(t.TempDir())
	for _, k := range envauth.SecretEnvKeys() {
		err := svc.Save(agentapi.Agent{AcpBackend: clicatalog.BackendCursor, Name: "secret-agent", Env: map[string]string{k: "x"}})
		if !hasCode(err, agentcodes.SecretEnvKey) {
			t.Fatalf("%s: err=%v", k, err)
		}
	}
	if err := svc.Save(agentapi.Agent{AcpBackend: clicatalog.BackendCursor, Name: "secret-agent", Env: map[string]string{"GITLAB_URL": "https://gl"}}); err != nil {
		t.Fatal(err)
	}
}

func TestSharedAgentSaveRejectsSecretEnvKeys(t *testing.T) {
	svc := agentcatalogtest.NewShared(t.TempDir())
	for _, k := range []string{envauth.EnvGitSSHKnownHosts, "GITLAB_TOKEN", "GRASP_CLAUDE_API_KEY", "ACP_DEEPSEEK_API_KEY", "ACP_DEEPSEEK_HARNESS_API_KEY"} {
		err := svc.Save(agentapi.SharedAgentConfig{Env: map[string]string{k: "h"}})
		if !hasCode(err, agentcodes.SecretEnvKey) {
			t.Fatalf("%s: err=%v", k, err)
		}
	}
}
