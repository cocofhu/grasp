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

	"github.com/cocofhu/grasp/internal/agentcapabilities"
	"github.com/cocofhu/grasp/internal/apperr"
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/envauth"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/modelrouting"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"

	"github.com/rs/zerolog/log"
)

// AgentService manages user-defined Agents on the filesystem. Each Agent owns a
// single working directory (a file tree) plus its MCP servers and env vars:
//
//	<root>/<agent>/workspace/<path...>   -- the agent's working dir (file tree)
//	<root>/<agent>/agent.json         -- MCP servers + environment vars
//
// Workflow nodes reference an agent by name via agent_profile. At run time the
// runtime copies the whole workspace/ tree into the sandbox config root (rules,
// skills, AGENTS.md, scripts, …), layers the platform base rules + the resolved
// mcp.json on top, and injects the env vars. Files the agent authors are loaded
// natively by the in-container ACP agent.
type AgentService struct {
	root                      string
	mu                        sync.Mutex
	vcs                       *WorkspaceVcsService
	validateCapabilities      func(string, *agentcapabilities.AgentCapabilities) error
	validateModelBinding      func(string, *modelrouting.Binding) error
	resolveModelConfiguration func(*modelrouting.Binding) (string, error)
	shared                    *SharedAgentService
}

type Options struct {
	Shared                    *SharedAgentService
	ValidateCapabilities      func(string, *agentcapabilities.AgentCapabilities) error
	ValidateModelBinding      func(string, *modelrouting.Binding) error
	ResolveModelConfiguration func(*modelrouting.Binding) (string, error)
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

// GraspToolMCP is the conventional name for the platform's run-scoped
// grasp-tool. The whole MCP config is user-authored; an Agent wires the
// grasp-tool by referencing the run-scoped template vars
// (${GRASP_ARTIFACT_URL} / ${GRASP_ARTIFACT_TOKEN}) in its url/headers.
const GraspToolMCP = sandbox.GraspToolMCP

// WorkDirName is the subfolder under each agent that holds its working-dir tree.
const WorkDirName = "workspace"

// Default sandbox-injection layout (sandbox protocol convention). Used when an
// Agent does not pin its own ConfigRoot / WorkspaceDir.
const (
	DefaultConfigRoot   = "/root/.cursor"
	DefaultWorkspaceDir = "/root/workspace"
)

// withDefaults returns the layout with empty fields filled by protocol defaults.
func layoutWithDefaults(l AgentLayout) AgentLayout {
	if strings.TrimSpace(l.ConfigRoot) == "" {
		l.ConfigRoot = DefaultConfigRoot
	}
	if strings.TrimSpace(l.WorkspaceDir) == "" {
		l.WorkspaceDir = DefaultWorkspaceDir
	}
	return l
}

// ErrInvalidAcpBackend is returned when a required acpBackend is empty or unknown.
var ErrInvalidAcpBackend = errors.New("invalid acpBackend")

// ErrInvalidAgentLanguage is returned when an Agent uses an unsupported language.
var ErrInvalidAgentLanguage = errors.New("invalid Agent language")

func validateAgentLanguage(language string) error {
	if _, err := lang.Parse(language); err != nil {
		return apperr.Wrap(ErrInvalidAgentLanguage, http.StatusBadRequest, apperr.AgentLanguageInvalid, err.Error(), map[string]any{"language": language})
	}
	return nil
}

// NormalizeAcpBackend returns the trimmed backend when it is known, else "".
func NormalizeAcpBackend(raw string) modelrouting.Backend {
	return clicatalog.NormalizeBackend(raw)
}

// ParseAcpBackend validates a required acpBackend.
func ParseAcpBackend(raw string) (modelrouting.Backend, error) {
	if b := NormalizeAcpBackend(raw); b != modelrouting.BackendUnset {
		return b, nil
	}
	if strings.TrimSpace(raw) == "" {
		return modelrouting.BackendUnset, fmt.Errorf("%w: acpBackend is required", ErrInvalidAcpBackend)
	}
	return modelrouting.BackendUnset, fmt.Errorf("%w: unknown acpBackend %q", ErrInvalidAcpBackend, strings.TrimSpace(raw))
}

// DefaultConfigRootForBackend returns the protocol default config root.
func DefaultConfigRootForBackend(backend modelrouting.Backend) string {
	if root := clicatalog.DefaultConfigRoot(backend); root != "" {
		return root
	}
	return DefaultConfigRoot
}

// agentConfig is the on-disk shape of agent.json (working-dir files live under
// the workspace/ subfolder).
type agentConfig struct {
	InheritModel       bool                                 `json:"inheritModel"`
	ModelBinding       *modelrouting.Binding                `json:"modelBinding,omitempty"`
	CredentialBindings map[string]*string                   `json:"credentialBindings,omitempty"`
	AcpBackend         modelrouting.Backend                 `json:"acpBackend,omitempty"`
	Language           string                               `json:"language,omitempty"`
	MCP                []MCPServer                          `json:"mcp,omitempty"`
	Env                map[string]string                    `json:"env,omitempty"`
	Layout             *AgentLayout                         `json:"layout,omitempty"`
	Capabilities       *agentcapabilities.AgentCapabilities `json:"capabilities,omitempty"`
	Icon               *AgentIcon                           `json:"icon,omitempty"`
}

// DefaultPlatformMCP returns the platform's built-in MCP server (the run-scoped
// grasp-tool) wired via template vars — the run URL/token are resolved per
// run (see runtime.mcpVars), so no secret is persisted. New agents get this by
// default so they can read/write artifacts and use plan/ask tools out of the box.
func DefaultPlatformMCP() []MCPServer {
	m, _ := MCPPresetServer(MCPPresetGraspTool)
	return []MCPServer{m}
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
	cfg := s.readConfig(name)
	layout := AgentLayout{}
	if cfg.Layout != nil {
		layout = *cfg.Layout
	}
	backend := NormalizeAcpBackend(string(cfg.AcpBackend))
	if strings.TrimSpace(layout.ConfigRoot) == "" {
		layout.ConfigRoot = DefaultConfigRootForBackend(backend)
	}
	layout = layoutWithDefaults(layout)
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
	return readTreeIfDir(filepath.Join(dir, WorkDirName))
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

func (s *AgentService) readConfig(name string) agentConfig {
	cfg := agentConfig{InheritModel: true}
	b, err := os.ReadFile(filepath.Join(s.root, sanitize(name), "agent.json"))
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(b, &cfg)
	return cfg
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

// ErrInvalidAgent wraps request-level Agent validation failures (bad
// capabilities, credential binding keys or file paths) so handlers answer 400.
var ErrInvalidAgent = errors.New("invalid agent")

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
		return agentWrite{}, fmt.Errorf("%w: invalid agent name", ErrInvalidAgent)
	}
	if err := validateAgentLanguage(a.Language); err != nil {
		return agentWrite{}, err
	}
	if err := ValidateAgentIcon(a.Icon); err != nil {
		return agentWrite{}, err
	}
	if a.Capabilities != nil {
		if err := s.validateCapabilities(name, a.Capabilities); err != nil {
			return agentWrite{}, fmt.Errorf("%w: %w", ErrInvalidAgent, err)
		}
	}
	if err := envauth.RejectSecretEnvKeys(a.Env); err != nil {
		return agentWrite{}, err
	}
	var err error
	a.CredentialBindings = withoutGitAuthorizationBindings(a.CredentialBindings)
	a.Env = withoutGitAuthorizationEnv(a.Env)
	for key := range a.CredentialBindings {
		if strings.TrimSpace(key) == "" || strings.TrimSpace(key) != key || envauth.IsPlatformReservedEnvKey(key) {
			return agentWrite{}, fmt.Errorf("%w: invalid credential binding key %q", ErrInvalidAgent, key)
		}
	}
	if a.ModelBinding != nil {
		if err := modelrouting.ValidateConfigurationReference(a.ModelBinding); err != nil {
			return agentWrite{}, fmt.Errorf("%w: %v", ErrInvalidAgent, err)
		}
		a.Env = withoutModelRoutingEnv(a.Env)
	}
	if !a.InheritModel && a.ModelBinding != nil && s.resolveModelConfiguration != nil {
		previousBackend := a.AcpBackend
		resolvedBackend, err := s.resolveModelConfiguration(a.ModelBinding)
		if err != nil {
			return agentWrite{}, fmt.Errorf("%w: %v", ErrInvalidAgent, err)
		}
		a.AcpBackend = modelrouting.Backend(resolvedBackend)
		if a.AcpBackend != previousBackend && a.Layout.ConfigRoot == DefaultConfigRootForBackend(previousBackend) {
			a.Layout.ConfigRoot = DefaultConfigRootForBackend(a.AcpBackend)
		}
	}
	effective := s.Effective(a)
	if a.InheritModel && effective.ModelBinding == nil {
		return agentWrite{}, fmt.Errorf("%w: workspace default model is not configured", ErrInvalidAgent)
	}
	backend, err := ParseAcpBackend(string(effective.AcpBackend))
	if err != nil {
		return agentWrite{}, err
	}
	if effective.ModelBinding != nil && s.validateModelBinding != nil {
		if err := s.validateModelBinding(string(backend), effective.ModelBinding); err != nil {
			return agentWrite{}, fmt.Errorf("%w: %v", ErrInvalidAgent, err)
		}
	}
	if effective.ModelBinding != nil {
		if err := validateAdditionalModelConfigurations(effective.ModelBinding, s.resolveModelConfiguration, s.validateModelBinding); err != nil {
			return agentWrite{}, fmt.Errorf("%w: %v", ErrInvalidAgent, err)
		}
	}
	storedBackend := backend
	if a.InheritModel {
		storedBackend = NormalizeAcpBackend(string(a.AcpBackend))
	}
	layout := layoutWithDefaults(a.Layout)
	if strings.TrimSpace(a.Layout.ConfigRoot) == "" {
		layout.ConfigRoot = DefaultConfigRootForBackend(storedBackend)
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
	work := filepath.Join(dir, WorkDirName)
	files := make([]agentWriteFile, 0, len(a.Files))
	for _, f := range a.Files {
		rel := safeRel(f.Path)
		if rel == "" {
			continue
		}
		full, err := underRoot(work, rel)
		if err != nil {
			return agentWrite{}, fmt.Errorf("%w: file %q: %w", ErrInvalidAgent, f.Path, err)
		}
		files = append(files, agentWriteFile{full: full, content: []byte(f.Content)})
	}
	return agentWrite{dir: dir, cfg: b, files: files}, nil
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
	work := filepath.Join(w.dir, WorkDirName)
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
	if IsProtectedOnboardingAgentName(name) {
		return ErrProtectedOnboardingAgent
	}
	n := sanitize(name)
	if n == "" {
		return fmt.Errorf("invalid agent name")
	}
	if IsProtectedOnboardingAgentName(n) {
		return ErrProtectedOnboardingAgent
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
	if IsProtectedOnboardingAgentName(old) || IsProtectedOnboardingAgentName(newName) {
		return ErrProtectedOnboardingAgent
	}
	o, n := sanitize(old), sanitize(newName)
	if IsProtectedOnboardingAgentName(o) || IsProtectedOnboardingAgentName(n) {
		return ErrProtectedOnboardingAgent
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
	d := filepath.Join(s.root, sanitize(name), WorkDirName)
	if fi, err := os.Stat(d); err == nil && fi.IsDir() {
		return d
	}
	return ""
}

// sanitize prevents path traversal in agent names (no ReplaceAll("..","") incomplete sanitization).
// Write-identity rules (Create/Rename targets) live in NormalizeAndValidateAgentName.
func sanitize(name string) string {
	return sanitizeAgentPath(name)
}
