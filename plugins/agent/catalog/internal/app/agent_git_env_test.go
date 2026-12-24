package app

import (
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
)

func TestAgentSaveDropsGitAuthorization(t *testing.T) {
	s := NewAgentService(t.TempDir())
	a := Agent{Name: "git-agent", AcpBackend: "cursor", ModelBinding: modelrouting.ConfigurationReference("sandbox-fixture"),
		Env: map[string]string{"GITLAB_URL": "https://gitlab.example", "FEATURE": "keep"}}
	if err := s.Save(a); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(a.Name)
	if got.Env["GITLAB_URL"] != "" || got.Env["FEATURE"] != "keep" {
		t.Fatalf("env = %+v", got.Env)
	}
	if withoutGitAuthorizationBindings(nil) != nil || withoutGitAuthorizationEnv(nil) != nil {
		t.Fatal("nil input changed")
	}
}
