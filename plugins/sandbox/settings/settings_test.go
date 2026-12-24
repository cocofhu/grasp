package settings

import (
	"strings"
	"testing"
	"time"

	preview "github.com/cocofhu/grasp/plugins/preview-expose/settings"
)

func TestSandboxDurationBounds(t *testing.T) {
	const limit = int((1<<63 - 1) / time.Minute)
	valid := SandboxConfig{IdleTTLMinutes: limit, MemoryTrimIdleMinutes: -1}
	valid.SetDefaults()
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		field  string
		config SandboxConfig
	}{
		{"idle_ttl_minutes", SandboxConfig{IdleTTLMinutes: limit + 1}},
		{"memory_trim_idle_minutes", SandboxConfig{MemoryTrimIdleMinutes: -limit - 1}},
		{"memory_trim_interval_minutes", SandboxConfig{MemoryTrimIntervalMinutes: limit + 1}},
	} {
		tc.config.SetDefaults()
		if err := tc.config.Validate(); err == nil || !strings.Contains(err.Error(), tc.field) {
			t.Errorf("%s overflow: %v", tc.field, err)
		}
	}
}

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
