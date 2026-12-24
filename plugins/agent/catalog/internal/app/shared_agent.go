package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
	"github.com/cocofhu/grasp/plugins/agent/catalog/internal/store"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
)

// sharedAgentDisk mirrors agent.json under data/shared-agent/.
type sharedAgentDisk struct {
	MCP    []MCPServer       `json:"mcp,omitempty"`
	Env    map[string]string `json:"env,omitempty"`
	Layout *AgentLayout      `json:"layout,omitempty"`
}

// SharedAgentService persists the shared Agent baseline on disk:
//
//	<root>/workspace/**  -- shared working-dir tree
//	<root>/agent.json    -- mcp / env / layout / meta
type SharedAgentService struct {
	root     string
	versions *store.Versions
}

// NewSharedAgentService opens a private workspace.
func NewSharedAgentService(root string) *SharedAgentService {
	_ = os.MkdirAll(root, 0o755)
	return &SharedAgentService{root: root}
}

// Root returns the on-disk root.
func (s *SharedAgentService) Root() string {
	if s.versions != nil {
		root, err := s.versions.View()
		if err != nil {
			reportRead(err)
			return ""
		}
		return root
	}
	return s.root
}

// Get returns the shared config. Missing files → empty valid config.
func (s *SharedAgentService) Get() SharedAgentConfig {
	cfg, err := s.Load()
	if err != nil {
		reportRead(err)
	}
	return cfg
}

// Load reports failures separately from an installation with no defaults.
func (s *SharedAgentService) Load() (SharedAgentConfig, error) {
	if s.versions != nil {
		root, err := s.versions.View()
		if err != nil {
			return SharedAgentConfig{}, err
		}
		s = &SharedAgentService{root: root}
	}
	unlock, err := lockCheckout(s.root)
	if err != nil {
		return SharedAgentConfig{}, err
	}
	defer unlock()
	var cfg sharedAgentDisk
	b, err := os.ReadFile(filepath.Join(s.root, "agent.json"))
	if err == nil {
		if err := json.Unmarshal(b, &cfg); err != nil {
			return SharedAgentConfig{}, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return SharedAgentConfig{}, err
	}
	layout := AgentLayout{}
	if cfg.Layout != nil {
		layout = *cfg.Layout
	}
	layout = layoutWithDefaults(layout)
	env := envauth.ModelIndependentEnv(cfg.Env)
	if env == nil {
		env = map[string]string{}
	}
	files, err := readTreeIfDir(filepath.Join(s.root, profile.WorkDirName))
	if err != nil {
		return SharedAgentConfig{}, err
	}
	if files == nil {
		files = []AgentFile{}
	}
	mcps := cfg.MCP
	if mcps == nil {
		mcps = []MCPServer{}
	}
	return SharedAgentConfig{
		Files:  files,
		MCP:    mcps,
		Env:    env,
		Layout: layout,
	}, nil
}

// Save writes the shared config (full replace of workspace + agent.json).
func (s *SharedAgentService) Save(cfg SharedAgentConfig) error {
	if s.versions != nil {
		return s.versions.Edit(func(root string) error { return NewSharedAgentService(root).Save(cfg) })
	}
	unlock, err := lockCheckout(s.root)
	if err != nil {
		return err
	}
	defer unlock()
	if err := envauth.RejectSecretEnvKeys(cfg.Env); err != nil {
		return err
	}
	cfg.Env = envauth.ModelIndependentEnv(cfg.Env)
	dir := s.root
	layout := layoutWithDefaults(cfg.Layout)
	disk := sharedAgentDisk{
		MCP:    cfg.MCP,
		Env:    cfg.Env,
		Layout: &layout,
	}
	b, err := json.MarshalIndent(disk, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "agent.json"), b, 0o644); err != nil {
		return err
	}
	work := filepath.Join(dir, profile.WorkDirName)
	if err := os.RemoveAll(work); err != nil {
		return err
	}
	if err := os.MkdirAll(work, 0o755); err != nil {
		return err
	}
	for _, f := range cfg.Files {
		rel := safeRel(f.Path)
		if rel == "" {
			continue
		}
		full, err := underRoot(work, rel)
		if err != nil {
			return fmt.Errorf("file %q: %w", f.Path, err)
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, []byte(f.Content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// WorkDir returns the shared workspace path when it exists.
func (s *SharedAgentService) WorkDir() string {
	if s.versions != nil {
		root, err := s.versions.View()
		if err != nil {
			reportRead(err)
			return ""
		}
		s = &SharedAgentService{root: root}
	}
	d := filepath.Join(s.root, profile.WorkDirName)
	if fi, err := os.Stat(d); err == nil && fi.IsDir() {
		return d
	}
	return ""
}

// ExtendOverlay merges shared workspace settings without changing the Agent model.
func ExtendOverlay(shared SharedAgentConfig, agent Agent) Agent {
	out := agent
	out.Files = mergeFiles(shared.Files, agent.Files)
	out.MCP = mergeMCP(shared.MCP, agent.MCP)
	out.Layout = layoutWithDefaults(mergeLayout(shared.Layout, agent.Layout))
	out.Env = envauth.OverlayEnv(envauth.ModelIndependentEnv(shared.Env), agent.Env)
	if out.Env == nil {
		out.Env = map[string]string{}
	}
	return out
}

func pickNonEmpty(primary, fallback string) string {
	if strings.TrimSpace(primary) != "" {
		return strings.TrimSpace(primary)
	}
	return strings.TrimSpace(fallback)
}

func mergeFiles(base, overlay []AgentFile) []AgentFile {
	byPath := map[string]AgentFile{}
	order := make([]string, 0, len(base)+len(overlay))
	add := func(f AgentFile) {
		p := safeRel(f.Path)
		if p == "" {
			return
		}
		if _, ok := byPath[p]; !ok {
			order = append(order, p)
		}
		byPath[p] = AgentFile{Path: p, Content: f.Content}
	}
	for _, f := range base {
		add(f)
	}
	for _, f := range overlay {
		add(f)
	}
	out := make([]AgentFile, 0, len(order))
	for _, p := range order {
		out = append(out, byPath[p])
	}
	return out
}

func mergeMCP(base, overlay []MCPServer) []MCPServer {
	byName := map[string]MCPServer{}
	order := make([]string, 0, len(base)+len(overlay))
	add := func(m MCPServer) {
		n := strings.TrimSpace(m.Name)
		if n == "" {
			return
		}
		m.Name = n
		if _, ok := byName[n]; !ok {
			order = append(order, n)
		}
		byName[n] = m
	}
	for _, m := range base {
		add(m)
	}
	for _, m := range overlay {
		add(m)
	}
	out := make([]MCPServer, 0, len(order))
	for _, n := range order {
		out = append(out, byName[n])
	}
	return out
}

func mergeLayout(base, overlay AgentLayout) AgentLayout {
	return AgentLayout{
		ConfigRoot:   pickNonEmpty(overlay.ConfigRoot, base.ConfigRoot),
		WorkspaceDir: pickNonEmpty(overlay.WorkspaceDir, base.WorkspaceDir),
	}
}
