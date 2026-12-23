package settings

import (
	"testing"

	preview "github.com/cocofhu/grasp/plugins/preview-expose/settings"
)

func TestRunnerPreviewOverridesAndValidation(t *testing.T) {
	cfg := SandboxConfig{Runners: []RunnerConfig{{ID: "first", APIKeyEnv: "TEST_FIRST"}, {ID: "second", APIKeyEnv: "TEST_SECOND", PreviewExpose: &preview.PreviewExposeConfig{Strategy: "none"}}}, DefaultRunner: "second"}
	cfg.SetDefaults()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	connections := cfg.PreviewConnections()
	if len(connections) != 2 || connections[0].ConnID != "first" || connections[0].Strategy != "" || connections[1].ConnID != "second" || connections[1].Strategy != "none" {
		t.Fatalf("connections: %+v", connections)
	}
	cfg.Env = map[string]string{"GITHUB_TOKEN": "example"}
	if err := cfg.Validate(); err == nil {
		t.Fatal("accepted global credential")
	}
}
