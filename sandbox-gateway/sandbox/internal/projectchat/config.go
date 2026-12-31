// Package projectchat owns the processes bound to a project's chat sessions.
// A native CLI may use process-wide globals, its home directory, or both. Give
// each binding its own process and home, while keeping the checkout shared.
package projectchat

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"backend/internal/agents"
)

type configFile struct {
	Name string `json:"name"`
	Data []byte `json:"data"`
	Exec bool   `json:"exec,omitempty"`
}

type launchConfig struct {
	// Discovery before a prompt uses only public schemas from the signed binding.
	PlatformTools json.RawMessage `json:"platformTools,omitempty"`
	// Included in the body digest, never forwarded to provider processes.
	ToolFingerprint string            `json:"toolFingerprint"`
	CWD             string            `json:"cwd"`
	Env             map[string]string `json:"env"`
	Files           []configFile      `json:"files,omitempty"`
}

var (
	safeID    = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,96}$`)
	envKey    = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
	errConfig = errors.New("invalid session configuration")
)

func inside(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && filepath.IsLocal(rel)
}

func validName(name string) bool {
	return filepath.IsLocal(name) && name != "." && filepath.Clean(name) == name && !strings.ContainsRune(name, 0)
}

func sourceDir(workspace string) string { return filepath.Join(filepath.Dir(workspace), "source") }

// openDirectory pins the working directory until the worker starts. A
// concurrent checkout must not be able to swap a validated path for a link.
func (spec launchConfig) openDirectory(workspace string) (*os.File, error) {
	// The project baseline occupies exactly the sibling source mount.
	// Pin it directly without granting access to any other sibling.
	if source := sourceDir(workspace); spec.CWD == source {
		dir, err := os.OpenFile(source, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
		if err != nil {
			return nil, errConfig
		}
		return dir, nil
	}
	rel, err := filepath.Rel(workspace, spec.CWD)
	if err != nil || !filepath.IsLocal(rel) || filepath.Clean(spec.CWD) != spec.CWD {
		return nil, errConfig
	}
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return nil, errConfig
	}
	defer func() { _ = root.Close() }()
	dir, err := root.OpenFile(rel, os.O_RDONLY|syscall.O_DIRECTORY, 0)
	if err != nil {
		return nil, errConfig
	}
	return dir, nil
}

func (spec launchConfig) configRoot() (string, error) {
	agent, ok := agents.Lookup(agents.Name(spec.Env["AGENT_PROVIDER"]))
	if !ok {
		return "", errConfig
	}
	root := spec.Env["CONFIG_ROOT"]
	if root == "" {
		root = agent.DefaultConfigRoot()
	}
	root = strings.TrimPrefix(strings.TrimPrefix(root, "/root/"), "/")
	if !validName(root) || root == ".grasp" || strings.HasPrefix(root, ".grasp/") {
		return "", errConfig
	}
	for k, v := range spec.Env {
		if !envKey.MatchString(k) || strings.ContainsRune(v, 0) {
			return "", errConfig
		}
	}
	for _, f := range spec.Files {
		if !validName(f.Name) {
			return "", errConfig
		}
	}
	return root, nil
}

// Start from a small set of toolchain and desktop values. The parent also
// carries the SSH login, injection credentials and sandbox control secret.
func (spec launchConfig) environment(id, home, configRoot string) []string {
	values := map[string]string{}
	for _, key := range []string{"PATH", "LANG", "LC_ALL", "TZ", "TERM", "DISPLAY", "GRASP_DESKTOP_RUN_DIR", "XAUTHORITY", "DBUS_SESSION_BUS_ADDRESS", "PLAYWRIGHT_BROWSERS_PATH", "JAVA_HOME", "GOROOT", "GOTOOLCHAIN", "GOPROXY", "NODE_PATH", "SSL_CERT_FILE", "SSL_CERT_DIR"} {
		if v := os.Getenv(key); v != "" {
			values[key] = v
		}
	}
	for k, v := range spec.Env {
		switch k {
		case "ROOT_PASSWORD", "ACP_BRIDGE_PASSWORD", "SANDBOX_INJECT", "SANDBOX_INJECT_HEADERS", "GRASP_RUNTIME_URL", "SSH_KEY", "GRASP_PROJECT_RUNTIME", "LD_PRELOAD", "LD_LIBRARY_PATH", "GIT_REPOS", "GIT_REPO_AUTHORS", "GRASP_CHAT_WORKER", "GRASP_WORKER_MCP":
			continue
		}
		values[k] = v
	}
	// Runtime-wide operator policy survives the isolated worker environment.
	const disableCompact = "GRASP_DISABLE_NATIVE_COMPACTION"
	if disabled := os.Getenv(disableCompact); disabled != "" {
		values[disableCompact] = disabled
	}
	for key, rel := range map[string]string{
		"HOME": ".", "TMPDIR": ".tmp", "XDG_CONFIG_HOME": ".config", "XDG_CACHE_HOME": ".cache", "XDG_STATE_HOME": ".local/state", "XDG_DATA_HOME": ".local/share",
	} {
		values[key] = filepath.Join(home, rel)
	}
	values["CONFIG_ROOT"] = filepath.Join(home, configRoot)
	if values["AGENT_PROVIDER"] == "codex" {
		values["CODEX_HOME"] = values["CONFIG_ROOT"]
	}
	values["WORKSPACE_DIR"] = spec.CWD
	values["PWD"] = spec.CWD
	values["GRASP_CHAT_WORKER"] = id
	values["GIT_CONFIG_GLOBAL"] = filepath.Join(os.Getenv("HOME"), ".gitconfig")
	env := make([]string, 0, len(values))
	for k, v := range values {
		env = append(env, k+"="+v)
	}
	return env
}

// install overlays only files provided by the server. A reconnect must retain
// the provider's session database. A removed tool/configuration must not
// survive by virtue of having once appeared in the overlay.
func (spec launchConfig) install(home, configRoot string) error {
	if err := os.MkdirAll(home, 0700); err != nil {
		return err
	}
	// Never follow a pre-existing link into a sibling chat's credentials.
	if resolved, err := filepath.EvalSymlinks(home); err != nil || resolved != home {
		return errConfig
	}
	root, err := os.OpenRoot(home)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	for _, dir := range []string{".tmp", ".grasp", configRoot} {
		if err := root.MkdirAll(dir, 0700); err != nil {
			return err
		}
	}
	const manifest = ".grasp/overlay.json"
	var old []string
	data, err := root.ReadFile(manifest)
	if err == nil {
		if err := json.Unmarshal(data, &old); err != nil {
			return fmt.Errorf("read config manifest: %w", err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, name := range old {
		if !validName(name) {
			return errConfig
		}
		if err := root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	names := make([]string, 0, len(spec.Files))
	for _, f := range spec.Files {
		names = append(names, filepath.Join(configRoot, f.Name))
	}
	data, err = json.Marshal(names)
	if err != nil {
		return err
	}
	if err := root.WriteFile(manifest, data, 0600); err != nil {
		return err
	}
	for i, f := range spec.Files {
		if f.Name == "mcp.json" && len(spec.PlatformTools) != 0 && spec.Env["AGENT_PROVIDER"] == "cursor" {
			f.Data, err = cursorMCPOverlay(f.Data)
			if err != nil {
				return err
			}
		}
		name := names[i]
		if err := root.MkdirAll(filepath.Dir(name), 0700); err != nil {
			return err
		}
		mode := fs.FileMode(0600)
		if f.Exec {
			mode = 0700
		}
		if err := root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		dst, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err != nil {
			return err
		}
		_, writeErr := dst.Write(f.Data)
		if err := errors.Join(writeErr, dst.Close()); err != nil {
			return err
		}
	}
	return nil
}

// The Cursor SDK discovers ~/.cursor/mcp.json as well as inline servers.
// Remove only our reserved entry from the disposable Worker copy. Its
// platform tools are registered by each SDK send instead.
func cursorMCPOverlay(data []byte) ([]byte, error) {
	var cfg map[string]json.RawMessage
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, errConfig
	}
	raw, ok := cfg["mcpServers"]
	if !ok {
		return data, nil
	}
	var servers map[string]json.RawMessage
	if err := json.Unmarshal(raw, &servers); err != nil {
		return nil, errConfig
	}
	delete(servers, "grasp-tool")
	cfg["mcpServers"], _ = json.Marshal(servers)
	return json.Marshal(cfg)
}
