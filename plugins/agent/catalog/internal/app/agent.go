package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/profile"
	"github.com/cocofhu/grasp/plugins/agent/catalog/internal/store"
	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/agent/modelconfig/api/modelrouting"
)

// AgentService materializes versioned snapshots. Each Agent owns a
// single working directory (a file tree) plus its MCP servers and env vars:
//
//	<root>/<agent>/workspace/<path...>   -- the agent's working dir (file tree)
//	<root>/<agent>/agent.json         -- MCP servers + environment vars
//
// Each chat loads its selected Agent's own configuration and files.
type AgentService struct {
	root     string
	versions *store.Versions
	checkout bool

	vcs                       *WorkspaceVcsService
	validateCapabilities      func(string, *grants.AgentCapabilities) error
	validateModelBinding      func(string, *modelrouting.AgentBinding) error
	resolveModelConfiguration func(*modelrouting.AgentBinding) (string, error)
}

type Options struct {
	RedisURL                  string
	ValidateCapabilities      func(string, *grants.AgentCapabilities) error
	ValidateModelBinding      func(string, *modelrouting.AgentBinding) error
	ResolveModelConfiguration func(*modelrouting.AgentBinding) (string, error)
}

// New operates on a private checkout, including its Git sidecars.
func New(root string, options Options) *AgentService {
	return &AgentService{
		root: root, vcs: NewWorkspaceVcsService(root),
		validateCapabilities: options.ValidateCapabilities, validateModelBinding: options.ValidateModelBinding,
		resolveModelConfiguration: options.ResolveModelConfiguration,
	}
}

// Root returns the directory containing the saved Agent profiles.
func (s *AgentService) Root() string {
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

// agentConfig is the on-disk shape of agent.json (working-dir files live under
// the workspace/ subfolder).
type agentConfig struct {
	ModelBinding       *modelrouting.AgentBinding `json:"modelBinding,omitempty"`
	CredentialBindings map[string]*string         `json:"credentialBindings,omitempty"`
	AcpBackend         clicatalog.Backend         `json:"acpBackend,omitempty"`
	MCP                []MCPServer                `json:"mcp,omitempty"`
	Env                map[string]string          `json:"env,omitempty"`
	Layout             *AgentLayout               `json:"layout,omitempty"`
	Capabilities       *grants.AgentCapabilities  `json:"capabilities,omitempty"`
	Icon               *AgentIcon                 `json:"icon,omitempty"`
}

// List returns a complete catalog in name order or a read error.
func (s *AgentService) List() ([]Agent, error) {
	s, err := s.view()
	if err != nil {
		return nil, err
	}
	unlock, err := s.lockCatalog()
	if err != nil {
		return nil, err
	}
	defer unlock()
	names, err := s.agentNames()
	if err != nil {
		return nil, err
	}
	out := make([]Agent, 0, len(names))
	for _, name := range names {
		a, ok, err := s.getUnlocked(name)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrWorkspaceAgentMissing
		}
		if err := profileCompatibility.Run(&a, a.AcpBackend); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

// Get implements the runtime getter. An unreadable profile cannot be launched.
func (s *AgentService) Get(name string) (Agent, bool) {
	a, ok, err := s.Lookup(name)
	if err != nil {
		reportRead(err)
	}
	return a, ok
}

// Lookup distinguishes an absent profile from an unavailable catalog.
func (s *AgentService) Lookup(name string) (Agent, bool, error) {
	var a Agent
	var ok bool
	var err error
	if s.versions == nil {
		a, ok, err = s.readProfile(name)
	} else {
		a, ok, err = s.versions.ReadProfile(name, func(root string) (Agent, bool, error) {
			return s.at(root).readProfile(name)
		})
	}
	if err != nil || !ok {
		return Agent{}, false, err
	}
	if err := profileCompatibility.Run(&a, a.AcpBackend); err != nil {
		return Agent{}, false, err
	}
	return a, true, nil
}

func (s *AgentService) readProfile(name string) (Agent, bool, error) {
	unlock, err := s.lockCatalog()
	if err != nil {
		return Agent{}, false, err
	}
	defer unlock()
	return s.getUnlocked(name)
}

func (s *AgentService) getUnlocked(name string) (Agent, bool, error) {
	n := sanitize(name)
	if n == "" {
		return Agent{}, false, nil
	}
	dir := filepath.Join(s.root, n)
	if info, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return Agent{}, false, nil
	} else if err != nil {
		return Agent{}, false, err
	} else if !info.IsDir() {
		return Agent{}, false, nil
	}
	cfg, err := s.readConfig(n)
	if err != nil {
		return Agent{}, false, err
	}
	executables := make(map[string]bool)
	files, err := s.readFiles(n, executables)
	if err != nil {
		return Agent{}, false, err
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
		Name:               name,
		CredentialBindings: cfg.CredentialBindings,
		ModelBinding:       cfg.ModelBinding,
		AcpBackend:         backend,
		Files:              files,
		ExecutableFiles:    executables,
		MCP:                cfg.MCP,
		Env:                env,
		Layout:             layout,
		Capabilities:       cfg.Capabilities,
		Icon:               cloneAgentIcon(cfg.Icon),
	}, true, nil
}

// readFiles loads the agent's working-dir tree from workspace/.
func (s *AgentService) readFiles(name string, executables map[string]bool) ([]AgentFile, error) {
	dir := filepath.Join(s.root, sanitize(name))
	return readTreeIfDir(filepath.Join(dir, profile.WorkDirName), executables)
}

func readTreeIfDir(dir string, executables map[string]bool) ([]AgentFile, error) {
	fi, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return nil, errors.New("agent workspace is not a directory")
	}
	var out []AgentFile
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || isWorkspacePlaceholder(d.Name()) {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if executables != nil {
			info, err := d.Info()
			if err != nil {
				return err
			}
			if info.Mode().IsRegular() && info.Mode()&0100 != 0 {
				executables[name] = true
			}
		}
		out = append(out, AgentFile{Path: name, Content: string(b)})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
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

func (s *AgentService) readConfig(name string) (agentConfig, error) {
	var cfg agentConfig
	b, err := os.ReadFile(filepath.Join(s.root, sanitize(name), "agent.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	// An invalid binding must not turn into an unconfigured draft.
	if err := json.Unmarshal(b, &cfg); err != nil {
		return agentConfig{}, err
	}
	return cfg, nil
}

// Create holds the catalog lock from name arbitration through publication
// and returns the exact version that won the name.
func (s *AgentService) Create(a Agent) (Agent, error) {
	if s.versions != nil {
		return editProfile(s, func(w *AgentService) (Agent, error) { return w.Create(a) })
	}
	unlock, err := s.lockCatalog()
	if err != nil {
		return Agent{}, err
	}
	defer unlock()
	if s.Exists(a.Name) {
		return Agent{}, profile.ErrAgentExists
	}
	if err := s.saveUnlocked(a); err != nil {
		return Agent{}, err
	}
	saved, ok, err := s.getUnlocked(a.Name)
	if err != nil {
		return Agent{}, err
	}
	if !ok {
		return Agent{}, errors.New("cannot read created agent")
	}
	return saved, nil
}

// Save writes an agent's working-dir tree + config, creating it if needed. The
// workspace/ tree is fully rewritten so removed files disappear from disk.
func (s *AgentService) Save(a Agent) error {
	if s.versions != nil {
		return s.versions.Edit(func(root string) error { w := s.at(root); return w.Save(a) })
	}
	unlock, lockErr := s.lockCatalog()
	if lockErr != nil {
		return lockErr
	}
	defer unlock()
	return s.saveUnlocked(a)
}

func (s *AgentService) saveUnlocked(a Agent) error {
	w, err := s.prepareSave(a)
	if err != nil {
		return err
	}
	return w.publish(nil)
}

// agentWriteFile stores a validated path relative to the staged workspace.
type agentWriteFile struct {
	rel     string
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
	backend, err := profile.ParseAcpBackend(string(a.AcpBackend))
	if err != nil {
		return agentWrite{}, err
	}
	if a.ModelBinding != nil && s.validateModelBinding != nil {
		if err := s.validateModelBinding(string(backend), a.ModelBinding); err != nil {
			return agentWrite{}, fmt.Errorf("%w: %v", profile.ErrInvalidAgent, err)
		}
	}
	if a.ModelBinding != nil {
		if err := validateAdditionalModelConfigurations(a.ModelBinding, s.resolveModelConfiguration, s.validateModelBinding); err != nil {
			return agentWrite{}, fmt.Errorf("%w: %v", profile.ErrInvalidAgent, err)
		}
	}
	layout := layoutWithDefaults(a.Layout)
	if strings.TrimSpace(a.Layout.ConfigRoot) == "" {
		layout.ConfigRoot = profile.DefaultConfigRootForBackend(backend)
	}
	cfg := agentConfig{
		CredentialBindings: a.CredentialBindings,
		ModelBinding:       a.ModelBinding,
		AcpBackend:         backend,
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
	files, err := prepareAgentFiles(dir, a.Files, len(b))
	if err != nil {
		return agentWrite{}, err
	}
	return agentWrite{dir: dir, cfg: b, files: files}, nil
}

func prepareAgentFiles(dir string, input []AgentFile, metadataBytes int) ([]agentWriteFile, error) {
	budget := agentConfigBudget{}
	if err := budget.addMetadata(metadataBytes); err != nil {
		return nil, err
	}
	work := filepath.Join(dir, profile.WorkDirName)
	paths := make(map[string]bool, len(input))
	files := make([]agentWriteFile, 0, len(input))
	for _, f := range input {
		rel := safeRel(f.Path)
		if rel == "" {
			continue
		}
		_, err := underRoot(work, rel)
		if err != nil {
			return nil, fmt.Errorf("%w: file %q: %w", profile.ErrInvalidAgent, f.Path, err)
		}
		if paths[rel] {
			return nil, fmt.Errorf("%w: duplicate file %q", profile.ErrInvalidAgent, rel)
		}
		if err := budget.addFile(rel, len(f.Content)); err != nil {
			return nil, err
		}
		paths[rel] = true
		files = append(files, agentWriteFile{rel: rel, content: []byte(f.Content)})
	}
	for _, f := range files {
		for parent := path.Dir(f.rel); parent != "."; parent = path.Dir(parent) {
			if paths[parent] {
				return nil, fmt.Errorf("%w: %q is both a file and directory", profile.ErrInvalidAgent, parent)
			}
		}
	}
	return files, nil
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
	if a.ModelBinding != nil && s.resolveModelConfiguration != nil {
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

// Delete removes an agent and all its files.
func (s *AgentService) Delete(name string) error {
	if s.versions != nil {
		return s.versions.Edit(func(root string) error { w := s.at(root); return w.Delete(name) })
	}
	unlock, lockErr := s.lockCatalog()
	if lockErr != nil {
		return lockErr
	}
	defer unlock()
	return s.deleteUnlocked(name)
}

func (s *AgentService) deleteUnlocked(name string) error {
	n := sanitize(name)
	if n == "" {
		return fmt.Errorf("invalid agent name")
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
	if s.versions != nil {
		return s.versions.Edit(func(root string) error { w := s.at(root); return w.Rename(old, newName) })
	}
	unlock, lockErr := s.lockCatalog()
	if lockErr != nil {
		return lockErr
	}
	defer unlock()
	o, n := sanitize(old), sanitize(newName)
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
	s, viewErr := s.view()
	if viewErr != nil {
		reportRead(viewErr)
		return false
	}
	n := sanitize(name)
	if n == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(s.root, n))
	return err == nil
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
