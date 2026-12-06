package services

import (
	"encoding/json"
	"github.com/cocofhu/grasp/internal/models"
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeAcpBackend(t *testing.T) {
	cases := map[string]models.AcpBackend{
		"cursor":           models.AcpBackendCursor,
		"claude_code":      models.AcpBackendClaudeCode,
		"codebuddy":        models.AcpBackendCodeBuddy,
		"trae":             models.AcpBackendTrae,
		"opencode":         models.AcpBackendOpenCode,
		"codex":            models.AcpBackendCodex,
		"deepseek_harness": models.AcpBackendDeepSeekHarness,
		"kimi_code":        models.AcpBackendKimiCode,
		"":                 "",
		"  trae  ":         models.AcpBackendTrae,
		"CURSOR":           "", // case-sensitive
		"bogus":            "",
	}
	for in, want := range cases {
		if got := NormalizeAcpBackend(in); got != want {
			t.Errorf("NormalizeAcpBackend(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDefaultConfigRootForBackend(t *testing.T) {
	cases := map[models.AcpBackend]string{
		models.AcpBackendCursor:          "/root/.cursor",
		models.AcpBackendClaudeCode:      "/root/.claude",
		models.AcpBackendCodeBuddy:       "/root/.codebuddy",
		models.AcpBackendTrae:            "/root/.trae",
		models.AcpBackendOpenCode:        "/root/.config/opencode",
		models.AcpBackendCodex:           "/root/.codex",
		models.AcpBackendDeepSeekHarness: "/root/.dsh",
		models.AcpBackendKimiCode:        "/root/.kimi-code",
		"unknown":                        "/root/.cursor",
	}
	for backend, want := range cases {
		if got := DefaultConfigRootForBackend(backend); got != want {
			t.Errorf("DefaultConfigRootForBackend(%q) = %q, want %q", backend, got, want)
		}
	}
}

// TestSaveGetBackendConfigRoot verifies that saving an Agent without an explicit
// ConfigRoot derives the backend's protocol default, and reading it back keeps
// that root while normalizing the backend.
func TestSaveGetBackendConfigRoot(t *testing.T) {
	root := t.TempDir()
	s := NewAgentService(root)

	cases := []struct {
		name        string
		backend     models.AcpBackend
		wantRoot    string
		wantBackend models.AcpBackend
	}{
		{"cursor-agent", models.AcpBackendCursor, "/root/.cursor", models.AcpBackendCursor},
		{"claude-agent", models.AcpBackendClaudeCode, "/root/.claude", models.AcpBackendClaudeCode},
		{"buddy-agent", models.AcpBackendCodeBuddy, "/root/.codebuddy", models.AcpBackendCodeBuddy},
		{"trae-agent", models.AcpBackendTrae, "/root/.trae", models.AcpBackendTrae},
		{"opencode-agent", models.AcpBackendOpenCode, "/root/.config/opencode", models.AcpBackendOpenCode},
		{"codex-agent", models.AcpBackendCodex, "/root/.codex", models.AcpBackendCodex},
		{"dsh-agent", models.AcpBackendDeepSeekHarness, "/root/.dsh", models.AcpBackendDeepSeekHarness},
		{"kimi-agent", models.AcpBackendKimiCode, "/root/.kimi-code", models.AcpBackendKimiCode},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := s.Save(Agent{
				Name:       tc.name,
				AcpBackend: tc.backend,
				Files:      []AgentFile{{Path: "rules/a.md", Content: "# a"}},
			}); err != nil {
				t.Fatal(err)
			}
			got, ok := s.Get(tc.name)
			if !ok {
				t.Fatal("agent not found after save")
			}
			if got.AcpBackend != tc.wantBackend {
				t.Errorf("AcpBackend = %q, want %q", got.AcpBackend, tc.wantBackend)
			}
			if got.Layout.ConfigRoot != tc.wantRoot {
				t.Errorf("ConfigRoot = %q, want %q", got.Layout.ConfigRoot, tc.wantRoot)
			}
			if got.Layout.WorkspaceDir != DefaultWorkspaceDir {
				t.Errorf("WorkspaceDir = %q, want %q", got.Layout.WorkspaceDir, DefaultWorkspaceDir)
			}

			// The backend + derived root are persisted on disk for the runtime reader.
			b, err := os.ReadFile(filepath.Join(root, tc.name, "agent.json"))
			if err != nil {
				t.Fatal(err)
			}
			var cfg agentConfig
			if err := json.Unmarshal(b, &cfg); err != nil {
				t.Fatal(err)
			}
			if cfg.AcpBackend != tc.wantBackend {
				t.Errorf("on-disk acpBackend = %q, want %q", cfg.AcpBackend, tc.wantBackend)
			}
			if cfg.Layout == nil || cfg.Layout.ConfigRoot != tc.wantRoot {
				t.Errorf("on-disk layout = %+v, want ConfigRoot %q", cfg.Layout, tc.wantRoot)
			}
		})
	}
}

// TestSaveExplicitConfigRootWins verifies a caller-pinned ConfigRoot is
// preserved even for a non-cursor backend (no default override).
func TestSaveExplicitConfigRootWins(t *testing.T) {
	root := t.TempDir()
	s := NewAgentService(root)
	if err := s.Save(Agent{
		Name:       "pinned",
		AcpBackend: models.AcpBackendClaudeCode,
		Layout:     AgentLayout{ConfigRoot: "/custom/home"},
		Files:      []AgentFile{{Path: "rules/a.md", Content: "# a"}},
	}); err != nil {
		t.Fatal(err)
	}
	got, ok := s.Get("pinned")
	if !ok {
		t.Fatal("agent not found")
	}
	if got.Layout.ConfigRoot != "/custom/home" {
		t.Fatalf("ConfigRoot = %q, want /custom/home", got.Layout.ConfigRoot)
	}
	if got.AcpBackend != models.AcpBackendClaudeCode {
		t.Fatalf("AcpBackend = %q, want claude_code", got.AcpBackend)
	}
}
