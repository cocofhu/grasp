package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cocofhu/grasp/plugins/agent/credentials/api/envauth"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/acp"
)

// ForProject selects just the settings shared by all sessions. Neither the
// sandbox shell nor a later chat may inherit the first Agent's configuration.
func (spec Spec) ForProject() Spec {
	env := map[string]string{"GRASP_PROJECT_RUNTIME": "1"}
	for _, k := range []string{BridgePasswordEnv, "ROOT_PASSWORD", "GIT_REPOS", EnvRepoAuthors, "GIT_USER_NAME", "GIT_USER_EMAIL", "SKIP_INNER_DOCKER", "INNER_DOCKER_STORAGE_DRIVER", "DOCKER_INSECURE_REGISTRIES", "SANDBOX_CHAT_IDLE_TIMEOUT"} {
		if value, ok := spec.Env[k]; ok {
			env[k] = value
		}
	}
	spec.Env, spec.ConfigHome, spec.ConfigRoot = env, "", ""
	spec.PlatformTools = nil
	return spec
}

func WithChatID(ctx context.Context, id string) context.Context {
	return acp.WithChatID(ctx, id)
}

// ChatConfigRoot is the physical path a credential refresh should address.
// ConfigRoot is relative to the session's own HOME even when a provider
// specifies the conventional absolute /root/.<tool> path.
func ChatConfigRoot(chatID, configRoot string) string {
	if !acp.ValidChatID(chatID) {
		return ""
	}
	root := strings.TrimPrefix(strings.TrimPrefix(configRoot, "/root/"), "/")
	if !filepath.IsLocal(root) || root == "." || path.Clean(root) != root {
		return ""
	}
	return path.Join("/root/.grasp/chats", chatID, root)
}

type chatFile struct {
	Name string `json:"name"`
	Data []byte `json:"data"`
	Exec bool   `json:"exec,omitempty"`
}

type chatConfig struct {
	// A CLI may cache tools at startup. A grant change must therefore
	// replace its Worker even when the stdio command stays the same.
	PlatformTools   []map[string]any  `json:"platformTools,omitempty"`
	ToolFingerprint string            `json:"toolFingerprint"`
	CWD             string            `json:"cwd"`
	Env             map[string]string `json:"env"`
	Files           []chatFile        `json:"files,omitempty"`
}

func makeChatConfig(spec Spec, cwd string, mcp json.RawMessage, grants []string) ([]byte, error) {
	env := spec.runtimeEnv()
	for _, key := range []string{"ROOT_PASSWORD", BridgePasswordEnv, "GIT_REPOS", EnvRepoAuthors, "SANDBOX_INJECT", "SANDBOX_INJECT_HEADERS", "GRASP_RUNTIME_URL", "SSH_KEY", "SANDBOX_CHAT_IDLE_TIMEOUT", "SANDBOX_MAX_CHATS"} {
		delete(env, key)
	}
	if spec.ConfigRoot != "" {
		env["CONFIG_ROOT"] = spec.ConfigRoot
	}
	tools := slices.Clone(grants)
	slices.Sort(tools)
	manifest, err := json.Marshal(struct {
		Servers json.RawMessage
		Tools   []string `json:",omitempty"`
	}{mcp, slices.Compact(tools)})
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(manifest)
	config := chatConfig{CWD: cwd, Env: env, PlatformTools: spec.PlatformTools, ToolFingerprint: hex.EncodeToString(digest[:])}
	if spec.ConfigHome != "" {
		err := filepath.WalkDir(spec.ConfigHome, func(filename string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			if !entry.Type().IsRegular() {
				return errors.New("invalid chat configuration entry")
			}
			name, err := filepath.Rel(spec.ConfigHome, filename)
			if err != nil {
				return err
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			data, err := os.ReadFile(filename)
			if err != nil {
				return err
			}
			config.Files = append(config.Files, chatFile{Name: filepath.ToSlash(name), Data: data, Exec: info.Mode()&0111 != 0})
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("read chat configuration: %w", err)
		}
	}
	return json.Marshal(config)
}

// OpenChat starts, updates or reattaches a single session. Connect always
// carries an explicit tool list, including when all grants were revoked.
func (s *Sandbox) OpenChat(ctx context.Context, chatID string, spec Spec, cwd string, mcp json.RawMessage, grants []string) (*ACPClient, error) {
	return s.OpenOrReuseChat(ctx, chatID, spec, cwd, mcp, grants, nil)
}

// OpenOrReuseChat still revalidates the entire configuration on every
// admission. Only a matching released channel can skip native preparation.
func (s *Sandbox) OpenOrReuseChat(ctx context.Context, chatID string, spec Spec, cwd string, mcp json.RawMessage, grants []string, prior *ACPClient) (*ACPClient, error) {
	if cwd == "" {
		cwd = s.WorkspaceDir
	}
	const jsonNull = "null"
	if len(mcp) == 0 || strings.TrimSpace(string(mcp)) == jsonNull {
		mcp = json.RawMessage("[]")
	}
	payload, err := makeChatConfig(spec, cwd, mcp, grants)
	if err != nil {
		return nil, err
	}
	client := s.ACP().WithChatID(chatID).WithSession(cwd, mcp).WithBridgeModel(spec.Env[envauth.EnvACPBridgeModel])
	if err := client.BindChatFrom(ctx, payload, prior); err != nil {
		return nil, fmt.Errorf("bind chat: %w", err)
	}
	if prior.ReusableBy(client) {
		return prior, nil
	}
	if err := client.Connect(ctx); err != nil {
		client.Close()
		return nil, fmt.Errorf("open chat: %w", err)
	}
	return client, nil
}

// CloseChat removes the execution binding only. Workspace files stay intact.
func (s *Sandbox) CloseChat(ctx context.Context, chatID string) error {
	return NewACPClient(s.Host, s.Port).WithPassword(s.Password).WithChatID(chatID).ReleaseChat(ctx)
}
