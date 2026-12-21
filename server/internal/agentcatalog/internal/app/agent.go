package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/internal/agentcapabilities"
	"github.com/cocofhu/grasp/internal/agentcatalog/api/profile"
	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
)

// AgentService manages user-defined Agents on the filesystem. Each Agent owns a
// single working directory (a file tree) plus its MCP servers and env vars:
//
//	<root>/<agent>/workspace/<path...>   -- the agent's working dir (file tree)
//	<root>/<agent>/agent.json         -- MCP servers + environment vars
//
// Each chat loads its selected Agent's own configuration and files.
type AgentService struct {
	root                      string
	mu                        sync.Mutex
	vcs                       *WorkspaceVcsService
	validateCapabilities      func(string, *agentcapabilities.AgentCapabilities) error
	validateModelBinding      func(string, *modelrouting.AgentBinding) error
	resolveModelConfiguration func(*modelrouting.AgentBinding) (string, error)
	shared                    *SharedAgentService
}

type Options struct {
	Shared                    *SharedAgentService
	ValidateCapabilities      func(string, *agentcapabilities.AgentCapabilities) error
	ValidateModelBinding      func(string, *modelrouting.AgentBinding) error
	ResolveModelConfiguration func(*modelrouting.AgentBinding) (string, error)
}

// New assembles the service and uses the existing filesystem and Git sidecar.
func New(root string, options Options) *AgentService {
	return &AgentService{
		root: root, vcs: NewWorkspaceVcsService(root), shared: options.Shared,
		validateCapabilities: options.ValidateCapabilities, validateModelBinding: options.ValidateModelBinding,
		resolveModelConfiguration: options.ResolveModelConfiguration,
	}
}

// Root returns the directory containing the saved Agent profiles.
func (s *AgentService) Root() string { return s.root }

// withDefaults returns the layout with empty fields filled by protocol defaults.
func layoutWithDefaults(l AgentLayout) AgentLayout {
	if strings.TrimSpace(l.ConfigRoot) == "" {
		l.ConfigRoot = profile.DefaultConfigRoot
	}
	if strings.TrimSpace(l.WorkspaceDir) == "" {
		l.WorkspaceDir = profile.DefaultWorkspaceDir
	}
	return l
}

// ErrInvalidAgentLanguage is returned when an Agent uses an unsupported language.
var ErrInvalidAgentLanguage = errors.New("invalid Agent language")

func validateAgentLanguage(language string) error {
	if _, err := lang.Parse(language); err != nil {
		return apperr.Wrap(ErrInvalidAgentLanguage, http.StatusBadRequest, apperr.AgentLanguageInvalid, err.Error(), map[string]any{"language": language})
	}
	return nil
}

// agentConfig is the on-disk shape of agent.json (working-dir files live under
// the workspace/ subfolder).
type agentConfig struct {
	InheritModel       bool                                 `json:"inheritModel"`
	ModelBinding       *modelrouting.AgentBinding           `json:"modelBinding,omitempty"`
	CredentialBindings map[string]*string                   `json:"credentialBindings,omitempty"`
	AcpBackend         clicatalog.Backend                   `json:"acpBackend,omitempty"`
	Language           string                               `json:"language,omitempty"`
	MCP                []MCPServer                          `json:"mcp,omitempty"`
	Env                map[string]string                    `json:"env,omitempty"`
	Layout             *AgentLayout                         `json:"layout,omitempty"`
	Capabilities       *agentcapabilities.AgentCapabilities `json:"capabilities,omitempty"`
	Icon               *AgentIcon                           `json:"icon,omitempty"`
}

// List returns all agents, sorted by name.
func (s *AgentService) List() []Agent {
	out := []Agent{}
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if a, ok := s.Get(e.Name()); ok {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Get returns one agent (working-dir files + mcp + env).
func (s *AgentService) Get(name string) (Agent, bool) {
	dir := filepath.Join(s.root, sanitize(name))
	if _, err := os.Stat(dir); err != nil {
		return Agent{}, false
	}
	cfg, ok := s.readConfig(name)
	if !ok {
		return Agent{}, false
	}
	layout := AgentLayout{}
	if cfg.Layout != nil {
		layout = *cfg.Layout
	}
	backend := profile.NormalizeAcpBackend(string(cfg.AcpBackend))
	if strings.TrimSpace(layout.ConfigRoot) == "" {
		layout.ConfigRoot = profile.DefaultConfigRootForBackend(backend)
	}
	layout = layoutWithDefaults(layout)
	if cfg.MCP == nil {
		cfg.MCP = []MCPServer{}
	}
	env := cfg.Env
	if env == nil {
		env = map[string]string{}
	}
	return Agent{
		InheritModel:       cfg.InheritModel,
		Name:               name,
		CredentialBindings: cfg.CredentialBindings,
		ModelBinding:       cfg.ModelBinding,
		AcpBackend:         backend,
		Language:           cfg.Language,
		Files:              s.readFiles(name),
		MCP:                cfg.MCP,
		Env:                env,
		Layout:             layout,
		Capabilities:       cfg.Capabilities,
		Icon:               cloneAgentIcon(cfg.Icon),
	}, true
}

// readFiles loads the agent's working-dir tree from workspace/.
func (s *AgentService) readFiles(name string) []AgentFile {
	dir := filepath.Join(s.root, sanitize(name))
	return readTreeIfDir(filepath.Join(dir, profile.WorkDirName))
}

func readTreeIfDir(dir string) []AgentFile {
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		return nil
	}
	return readTree(dir)
}

// readTree walks dir and returns every file as a slash-relative AgentFile.
func readTree(dir string) []AgentFile {
	var out []AgentFile
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if isWorkspacePlaceholder(d.Name()) {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		out = append(out, AgentFile{Path: filepath.ToSlash(rel), Content: string(b)})
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// safeRel cleans a working-dir-relative path and rejects traversal/absolute paths.
func safeRel(p string) string {
	p = strings.TrimSpace(filepath.ToSlash(p))
	if p == "" {
		return ""
	}
	if filepath.IsAbs(p) || strings.HasPrefix(p, "/") {
		return ""
	}
	p = strings.TrimPrefix(path.Clean("/"+p), "/")
	if p == "" || p == ".." || strings.HasPrefix(p, "../") || strings.Contains(p, "..") {
		return ""
	}
	return p
}

// underRoot joins root/rel and asserts the result stays within root (Zip Slip /
// path-traversal barrier for CodeQL #17/#18/#19).
func underRoot(root, rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" || filepath.IsAbs(rel) || strings.Contains(rel, "..") {
		return "", fmt.Errorf("invalid path %q", rel)
	}
	if !filepath.IsLocal(rel) {
		return "", fmt.Errorf("non-local path %q", rel)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	full := filepath.Join(absRoot, rel)
	absFull, err := filepath.Abs(full)
	if err != nil {
		return "", err
	}
	sep := string(os.PathSeparator)
	if absFull != absRoot && !strings.HasPrefix(absFull, absRoot+sep) {
		return "", fmt.Errorf("path %q escapes root", rel)
	}
	return absFull, nil
}

func (s *AgentService) readConfig(name string) (agentConfig, bool) {
	cfg := agentConfig{InheritModel: true}
	b, err := os.ReadFile(filepath.Join(s.root, sanitize(name), "agent.json"))
	if err != nil {
		return cfg, errors.Is(err, fs.ErrNotExist)
	}
	// Never run an invalid local binding with the installation default.
	if err := json.Unmarshal(b, &cfg); err != nil {
		return agentConfig{}, false
	}
	return cfg, true
}

// Save writes an agent's working-dir tree + config, creating it if needed. The
// workspace/ tree is fully rewritten so removed files disappear from disk.
func (s *AgentService) Save(a Agent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveUnlocked(a)
}

func (s *AgentService) saveUnlocked(a Agent) error {
	w, err := s.prepareSave(a)
	if err != nil {
		return err
	}
	_, statErr := os.Stat(w.dir)
	created := errors.Is(statErr, fs.ErrNotExist)
	if err := w.write(); err != nil {
		if created {
			// A failed create must not leave a half-written agent behind:
			// List() would show it as if the request had succeeded.
			if rmErr := os.RemoveAll(w.dir); rmErr != nil {
				log.Warn().Err(rmErr).Str("dir", w.dir).Msg("roll back failed agent create")
			}
		}
		return err
	}
	return nil
}

// agentWriteFile is one validated workspace file with its absolute target.
type agentWriteFile struct {
	full    string
	content []byte
}

// agentWrite is a fully validated save. prepareSave builds it without touching
// disk, so every validation failure happens before the first write.
type agentWrite struct {
	dir   string
	cfg   []byte
	files []agentWriteFile
}

// prepareSave runs every Agent save validation and renders agent.json. It
// performs no filesystem writes.
func (s *AgentService) prepareSave(a Agent) (agentWrite, error) {
	name := sanitize(a.Name)
	if name == "" {
		return agentWrite{}, fmt.Errorf("%w: invalid agent name", profile.ErrInvalidAgent)
	}
	if err := validateAgentLanguage(a.Language); err != nil {
		return agentWrite{}, err
	}
	if err := profile.ValidateAgentIcon(a.Icon); err != nil {
		return agentWrite{}, err
	}
	if a.Capabilities != nil {
		if err := s.validateCapabilities(name, a.Capabilities); err != nil {
			return agentWrite{}, fmt.Errorf("%w: %w", profile.ErrInvalidAgent, err)
		}
	}
	if err := envauth.RejectSecretEnvKeys(a.Env); err != nil {
		return agentWrite{}, err
	}
	if err := s.prepareAgentBindings(&a); err != nil {
		return agentWrite{}, err
	}
	effective := s.Effective(a)
	if a.InheritModel && effective.ModelBinding == nil {
		return agentWrite{}, fmt.Errorf("%w: installation default model is not configured", profile.ErrInvalidAgent)
	}
	backend, err := profile.ParseAcpBackend(string(effective.AcpBackend))
	if err != nil {
		return agentWrite{}, err
	}
	if effective.ModelBinding != nil && s.validateModelBinding != nil {
		if err := s.validateModelBinding(string(backend), effective.ModelBinding); err != nil {
			return agentWrite{}, fmt.Errorf("%w: %v", profile.ErrInvalidAgent, err)
		}
	}
	if effective.ModelBinding != nil {
		if err := validateAdditionalModelConfigurations(effective.ModelBinding, s.resolveModelConfiguration, s.validateModelBinding); err != nil {
			return agentWrite{}, fmt.Errorf("%w: %v", profile.ErrInvalidAgent, err)
		}
	}
	storedBackend := backend
	if a.InheritModel {
		storedBackend = profile.NormalizeAcpBackend(string(a.AcpBackend))
	}
	layout := layoutWithDefaults(a.Layout)
	if strings.TrimSpace(a.Layout.ConfigRoot) == "" {
		layout.ConfigRoot = profile.DefaultConfigRootForBackend(storedBackend)
	}
	cfg := agentConfig{
		InheritModel:       a.InheritModel,
		CredentialBindings: a.CredentialBindings,
		ModelBinding:       a.ModelBinding,
		AcpBackend:         storedBackend,
		Language:           a.Language,
		MCP:                a.MCP,
		Env:                a.Env,
		Layout:             &layout,
		Capabilities:       a.Capabilities,
		Icon:               cloneAgentIcon(a.Icon),
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return agentWrite{}, err
	}
	dir := filepath.Join(s.root, name)
	work := filepath.Join(dir, profile.WorkDirName)
	files := make([]agentWriteFile, 0, len(a.Files))
	for _, f := range a.Files {
		rel := safeRel(f.Path)
		if rel == "" {
			continue
		}
		full, err := underRoot(work, rel)
		if err != nil {
			return agentWrite{}, fmt.Errorf("%w: file %q: %w", profile.ErrInvalidAgent, f.Path, err)
		}
		files = append(files, agentWriteFile{full: full, content: []byte(f.Content)})
	}
	return agentWrite{dir: dir, cfg: b, files: files}, nil
}

func (s *AgentService) prepareAgentBindings(a *Agent) error {
	a.CredentialBindings = withoutGitAuthorizationBindings(a.CredentialBindings)
	a.Env = withoutGitAuthorizationEnv(a.Env)
	for key := range a.CredentialBindings {
		if strings.TrimSpace(key) == "" || strings.TrimSpace(key) != key || envauth.IsPlatformReservedEnvKey(key) {
			return fmt.Errorf("%w: invalid credential binding key %q", profile.ErrInvalidAgent, key)
		}
	}
	if a.ModelBinding != nil {
		if err := modelrouting.ValidateConfigurationReference(a.ModelBinding); err != nil {
			return fmt.Errorf("%w: %v", profile.ErrInvalidAgent, err)
		}
		a.Env = withoutModelRoutingEnv(a.Env)
	}
	if !a.InheritModel && a.ModelBinding != nil && s.resolveModelConfiguration != nil {
		previousBackend := a.AcpBackend
		resolvedBackend, err := s.resolveModelConfiguration(a.ModelBinding)
		if err != nil {
			return fmt.Errorf("%w: %v", profile.ErrInvalidAgent, err)
		}
		a.AcpBackend = clicatalog.Backend(resolvedBackend)
		if a.AcpBackend != previousBackend && a.Layout.ConfigRoot == profile.DefaultConfigRootForBackend(previousBackend) {
			a.Layout.ConfigRoot = profile.DefaultConfigRootForBackend(a.AcpBackend)
		}
	}
	return nil
}

// write puts a prepared save on disk. The workspace/ tree is fully rewritten
// so removed files disappear.
func (w agentWrite) write() error {
	if err := os.MkdirAll(w.dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(w.dir, "agent.json"), w.cfg, 0o644); err != nil {
		return err
	}
	work := filepath.Join(w.dir, profile.WorkDirName)
	if err := os.RemoveAll(work); err != nil {
		return err
	}
	if err := os.MkdirAll(work, 0o755); err != nil {
		return err
	}
	for _, f := range w.files {
		if err := os.MkdirAll(filepath.Dir(f.full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(f.full, f.content, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// Delete removes an agent and all its files.
func (s *AgentService) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.deleteUnlocked(name)
}

func (s *AgentService) deleteUnlocked(name string) error {
	if s.Builtins().IsProtectedOnboardingAgentName(name) {
		return profile.ErrProtectedOnboardingAgent
	}
	n := sanitize(name)
	if n == "" {
		return fmt.Errorf("invalid agent name")
	}
	if s.Builtins().IsProtectedOnboardingAgentName(n) {
		return profile.ErrProtectedOnboardingAgent
	}
	if s.vcs != nil {
		_ = s.vcs.DeleteAgent(n)
	}
	return os.RemoveAll(filepath.Join(s.root, n))
}

// Rename atomically renames an agent directory (old -> newName) via os.Rename,
// so the change either fully succeeds or leaves the old agent untouched (no
// half-copied intermediate state).
func (s *AgentService) Rename(old, newName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Builtins().IsProtectedOnboardingAgentName(old) || s.Builtins().IsProtectedOnboardingAgentName(newName) {
		return profile.ErrProtectedOnboardingAgent
	}
	o, n := sanitize(old), sanitize(newName)
	if s.Builtins().IsProtectedOnboardingAgentName(o) || s.Builtins().IsProtectedOnboardingAgentName(n) {
		return profile.ErrProtectedOnboardingAgent
	}
	if o == "" || n == "" {
		return fmt.Errorf("invalid agent name")
	}
	if o == n {
		return nil
	}
	if !s.Exists(o) {
		return fmt.Errorf("agent %q not found", old)
	}
	if s.Exists(n) {
		return fmt.Errorf("agent %q already exists", newName)
	}
	if err := os.Rename(filepath.Join(s.root, o), filepath.Join(s.root, n)); err != nil {
		return err
	}
	if s.vcs != nil {
		if err := s.vcs.RenameAgent(o, n); err != nil {
			return err
		}
	}
	return nil
}

// Exists reports whether an agent directory is present.
func (s *AgentService) Exists(name string) bool {
	n := sanitize(name)
	if n == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(s.root, n))
	return err == nil
}

// WorkDir returns the agent's on-disk workspace/ directory if it exists.
func (s *AgentService) WorkDir(name string) string {
	d := filepath.Join(s.root, sanitize(name), profile.WorkDirName)
	if fi, err := os.Stat(d); err == nil && fi.IsDir() {
		return d
	}
	return ""
}

// sanitize prevents path traversal in agent names (no ReplaceAll("..","") incomplete sanitization).
// Write-identity rules (Create/Rename targets) live in profile.NormalizeAndValidateAgentName.
func sanitize(name string) string {
	return profile.SanitizeAgentPath(name)
}

func cloneAgentIcon(icon *AgentIcon) *AgentIcon {
	if icon == nil {
		return nil
	}
	cp := *icon
	return &cp
}
