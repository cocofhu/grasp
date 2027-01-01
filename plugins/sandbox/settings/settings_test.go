package settings

import (
	"strings"
	"testing"
	"time"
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
		{"idle_ttl_minutes", SandboxConfig{IdleTTLMinutes: -1}},
		{"chat_idle_timeout_seconds", SandboxConfig{ChatIdleTimeoutSeconds: -1}},
		{"max_sandboxes", SandboxConfig{MaxSandboxes: -1}},
		{"memory_trim_idle_minutes", SandboxConfig{MemoryTrimIdleMinutes: -limit - 1}},
		{"memory_trim_interval_minutes", SandboxConfig{MemoryTrimIntervalMinutes: limit + 1}},
	} {
		tc.config.SetDefaults()
		if err := tc.config.Validate(); err == nil || !strings.Contains(err.Error(), tc.field) {
			t.Errorf("expected validation error for %s, got %v", tc.field, err)
		}
	}
}

func TestRunnerPreviewOverridesAndValidation(t *testing.T) {
	cfg := SandboxConfig{Pools: []PoolConfig{{ID: "first", ControlURL: "https://first.test", APIKeyEnv: "TEST_FIRST"}, {ID: "second", ControlURL: "https://second.test", APIKeyEnv: "TEST_SECOND", PreviewExpose: &PreviewExposeConfig{Strategy: "none"}}}, DefaultPool: "second"}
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

func TestPoolControlOrigins(t *testing.T) {
	for _, origin := range []string{"http://gateway:8090", "https://gateway.example/", "https://[::1]:443"} {
		if !validControlURL(origin) {
			t.Errorf("rejected %q", origin)
		}
	}
	for _, origin := range []string{"", "ftp://gateway", "gateway:8090", "http://", "https://:443", "https://gateway:", "http://gateway:0", "http://gateway:65536", "http://gateway:port", "http://user@gateway", "http://gateway/?", "https://gateway/#", "https://gateway/api", "http://gateway/%2f", "https://*", "http://[not-ip]"} {
		if validControlURL(origin) {
			t.Errorf("accepted %q", origin)
		}
	}
}

func TestInvalidChatIdleEnv(t *testing.T) {
	var cfg SandboxConfig
	err := cfg.ApplyEnv(func(key string) string {
		if key == "GRASP_CHAT_IDLE_SEC" {
			return "invalid"
		}
		return ""
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "GRASP_CHAT_IDLE_SEC") {
		t.Fatalf("malformed timeout accepted: %v", err)
	}
}
