package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/models"
)

const (
	listCredentialsTool = "list_credentials"
	useCredentialTool   = "use_credential"
	getTOTPTool         = "get_totp"
)

// credentialUseTimeout bounds one use_credential call, which writes files over SSH.
const credentialUseTimeout = 45 * time.Second

// AgentCredential is one entry of list_credentials. It never carries a secret.
type AgentCredential struct {
	ID     string         `json:"id"`
	Name   string         `json:"name"`
	Kind   string         `json:"kind"`
	Scope  string         `json:"scope"`
	Note   string         `json:"note,omitempty"`
	Fields map[string]any `json:"fields,omitempty"`
	TOTP   bool           `json:"totp,omitempty"`
	// InSandbox is set when this sandbox already holds the current revision.
	InSandbox *CredentialUse `json:"inSandbox,omitempty"`
}

// CredentialUse tells the Agent where use_credential put a credential and how
// to use it. Secrets stay in the files.
type CredentialUse struct {
	ID     string         `json:"id"`
	Name   string         `json:"name"`
	Kind   string         `json:"kind"`
	Files  []string       `json:"files"`
	Usage  string         `json:"usage"`
	Fields map[string]any `json:"fields,omitempty"`
}

// CredentialBroker serves Agent credentials to the sandbox of a run scope.
// The broker authorizes each credential against the scope's owner.
type CredentialBroker interface {
	ListAgentCredentials(runID, nodeID string) ([]AgentCredential, error)
	UseAgentCredential(ctx context.Context, runID, nodeID, credentialID string) (CredentialUse, error)
	AgentCredentialTOTP(runID, nodeID, credentialID string) (code string, validSeconds int, err error)
}

// SetCredentialBroker wires the Agent credential tools. Nil leaves them unlisted.
func (h *Host) SetCredentialBroker(b CredentialBroker) {
	h.mu.Lock()
	h.credentials = b
	h.mu.Unlock()
}

func (h *Host) credentialBroker() CredentialBroker {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.credentials
}

func isCredentialTool(name string) bool {
	return name == listCredentialsTool || name == useCredentialTool || name == getTOTPTool
}

// credentialToolsListed reports whether runID's active Agent may take
// credentials: every Solo session, and workflow nodes granted use_credentials.
func (h *Host) credentialToolsListed(runID string) bool {
	if h.credentialBroker() == nil {
		return false
	}
	node := h.ActiveNode(runID)
	if strings.HasPrefix(runID, models.SoloArtifactRunPrefix) {
		return node == "solo"
	}
	return node != "" && node != "mcp" && h.ActiveCaps(runID).HasTool(models.ToolUseCredentials)
}

func (h *Host) runCredentialTool(runID, token, name string, args map[string]any) (string, bool) {
	fail := func(msg string) (string, bool) { return name + " failed: " + msg, true }
	if !h.authorize(runID, token) {
		return fail(ErrUnauthorized.Error())
	}
	if !h.credentialToolsListed(runID) {
		return "unknown tool: " + name, true
	}
	for key := range args {
		if key != "id" || name == listCredentialsTool {
			return fail(fmt.Sprintf("unsupported argument %q", key))
		}
	}
	broker := h.credentialBroker()
	node := h.ActiveNode(runID)
	id := strings.TrimSpace(asString(args["id"]))
	if name != listCredentialsTool && id == "" {
		return fail("id is required")
	}
	var out any
	switch name {
	case listCredentialsTool:
		items, err := broker.ListAgentCredentials(runID, node)
		if err != nil {
			return fail(err.Error())
		}
		out = map[string]any{"credentials": items}
	case useCredentialTool:
		ctx, cancel := context.WithTimeout(context.Background(), credentialUseTimeout)
		defer cancel()
		use, err := broker.UseAgentCredential(ctx, runID, node, id)
		if err != nil {
			return fail(err.Error())
		}
		out = use
	default:
		code, valid, err := broker.AgentCredentialTOTP(runID, node, id)
		if err != nil {
			return fail(err.Error())
		}
		out = map[string]any{"code": code, "validSeconds": valid}
	}
	data, err := json.Marshal(out)
	if err != nil {
		return fail(err.Error())
	}
	return string(data), false
}

// ErrCredentialUnavailable answers a credential the scope cannot see, the
// same way as one that does not exist.
var ErrCredentialUnavailable = errors.New("凭据不存在或当前会话无权使用")

func credentialTools() []map[string]any {
	idSchema := map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"id"},
		"properties": map[string]any{"id": map[string]any{"type": "string", "description": "list_credentials 或 @ 引用给出的凭据 ID，形如 cred-xxxx"}},
	}
	return []map[string]any{
		{
			"name":        listCredentialsTool,
			"description": "列出当前会话可用的 Agent 凭据（账号密码、API Key、配置文件、SSH 私钥）。只返回名称、类型、使用说明和非敏感字段（登录地址、用户名、环境变量名、文件路径、主机），不含任何密钥。inSandbox 表示当前沙箱已放好该凭据。用户 @ 某个凭据时优先用它；遵守每个凭据的 note。",
			"annotations": map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
			"inputSchema": map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
		},
		{
			"name": useCredentialTool,
			"description": "把一个 Agent 凭据放进当前沙箱，只返回文件位置和用法，不返回密钥本身。api_key：写成 env 文件，在需要的命令前 source 它，不要 export 到全局 shell；file：写到凭据指定的路径；ssh_private_key：写好私钥和 ~/.ssh/config，直接 ssh 返回的主机别名；login：用户名和密码写进 JSON 文件，登录网页时从文件读取再填入表单。" +
				"不要在回复、日志、提交或产物里输出凭据内容，也不要把文件复制进工作目录。同一沙箱内重复调用会按最新版本覆盖。",
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
			"inputSchema": idSchema,
		},
		{
			"name":        getTOTPTool,
			"description": "为配置了动态码的账号密码凭据计算当前 6 位 TOTP 动态码，用于登录时的二次验证。validSeconds 是剩余有效秒数，不足 5 秒时请稍后再取。",
			"annotations": map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": false, "openWorldHint": false},
			"inputSchema": idSchema,
		},
	}
}

// Credential tool names recorded on credential.use audit events.
const (
	CredentialToolUse  = useCredentialTool
	CredentialToolTOTP = getTOTPTool
)
