package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
)

func TestNormalizeAcpBackend(t *testing.T) {
	cases := map[string]clicatalog.Backend{
		"cursor":           clicatalog.BackendCursor,
		"claude_code":      clicatalog.BackendClaudeCode,
		"codebuddy":        clicatalog.BackendCodeBuddy,
		"trae":             clicatalog.BackendTrae,
		"opencode":         clicatalog.BackendOpenCode,
		"codex":            clicatalog.BackendCodex,
		"deepseek_harness": clicatalog.BackendDeepSeekHarness,
		"kimi_code":        clicatalog.BackendKimiCode,
		"":                 "",
		"  trae  ":         clicatalog.BackendTrae,
		"CURSOR":           "", // case-sensitive
		"bogus":            "",
	}
	for in, want := range cases {
		if got := profile.NormalizeAcpBackend(in); got != want {
			t.Errorf("profile.NormalizeAcpBackend(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDefaultConfigRootForBackend(t *testing.T) {
	cases := map[clicatalog.Backend]string{clicatalog.BackendCursor: "/root/.cursor", clicatalog.BackendClaudeCode: "/root/.claude", clicatalog.BackendCodeBuddy: "/root/.codebuddy", clicatalog.BackendTrae: "/root/.trae", clicatalog.BackendOpenCode: "/root/.config/opencode", clicatalog.BackendCodex: "/root/.codex", clicatalog.BackendDeepSeekHarness: "/root/.dsh", clicatalog.BackendKimiCode: "/root/.kimi-code", "unknown": "/root/.cursor"}
	for backend, want := range cases {
		if got := profile.DefaultConfigRootForBackend(backend); got != want {
			t.Errorf("profile.DefaultConfigRootForBackend(%q) = %q, want %q", backend, got, want)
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
		backend     clicatalog.Backend
		wantRoot    string
		wantBackend clicatalog.Backend
	}{
		{"cursor-agent", clicatalog.BackendCursor, "/root/.cursor", clicatalog.BackendCursor},
		{"claude-agent", clicatalog.BackendClaudeCode, "/root/.claude", clicatalog.BackendClaudeCode},
		{"buddy-agent", clicatalog.BackendCodeBuddy, "/root/.codebuddy", clicatalog.BackendCodeBuddy},
		{"trae-agent", clicatalog.BackendTrae, "/root/.trae", clicatalog.BackendTrae},
		{"opencode-agent", clicatalog.BackendOpenCode, "/root/.config/opencode", clicatalog.BackendOpenCode},
		{"codex-agent", clicatalog.BackendCodex, "/root/.codex", clicatalog.BackendCodex},
		{"dsh-agent", clicatalog.BackendDeepSeekHarness, "/root/.dsh", clicatalog.BackendDeepSeekHarness},
		{"kimi-agent", clicatalog.BackendKimiCode, "/root/.kimi-code", clicatalog.BackendKimiCode},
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
			if got.Layout.WorkspaceDir != profile.DefaultWorkspaceDir {
				t.Errorf("WorkspaceDir = %q, want %q", got.Layout.WorkspaceDir, profile.DefaultWorkspaceDir)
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
		AcpBackend: clicatalog.BackendClaudeCode,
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
	if got.AcpBackend != clicatalog.BackendClaudeCode {
		t.Fatalf("AcpBackend = %q, want claude_code", got.AcpBackend)
	}
}
