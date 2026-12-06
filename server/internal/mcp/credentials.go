package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/prompts"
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
	ListAgentCredentials(runID, nodeID string, l lang.Tag) ([]AgentCredential, error)
	UseAgentCredential(ctx context.Context, runID, nodeID, credentialID string, l lang.Tag) (CredentialUse, error)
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

// credentialToolsAllowed checks the same node binding that receives the files.
func credentialToolsAllowed(runID, node string, caps *models.AgentCapabilities) bool {
	if strings.HasPrefix(runID, models.SoloArtifactRunPrefix) {
		return node == "solo"
	}
	return node != "" && node != "mcp" && caps.HasTool(models.ToolUseCredentials)
}

func (h *Host) runCredentialTool(runID, token, name string, args map[string]any) (string, bool) {
	fail := func(msg string) (string, bool) { return name + " failed: " + msg, true }
	if !h.authorize(runID, token) {
		return fail(h.message(runID, ErrUnauthorized))
	}
	broker := h.credentialBroker()
	node, caps, l := h.activeBinding(runID)
	if broker == nil || !credentialToolsAllowed(runID, node, caps) {
		return "unknown tool: " + name, true
	}
	for key := range args {
		if key != "id" || name == listCredentialsTool {
			return fail(fmt.Sprintf("unsupported argument %q", key))
		}
	}
	id := strings.TrimSpace(asString(args["id"]))
	if name != listCredentialsTool && id == "" {
		return fail("id is required")
	}
	var out any
	switch name {
	case listCredentialsTool:
		items, err := broker.ListAgentCredentials(runID, node, l)
		if err != nil {
			return fail(prompts.Message(l, err))
		}
		out = map[string]any{"credentials": items}
	case useCredentialTool:
		ctx, cancel := context.WithTimeout(context.Background(), credentialUseTimeout)
		defer cancel()
		use, err := broker.UseAgentCredential(ctx, runID, node, id, l)
		if err != nil {
			return fail(prompts.Message(l, err))
		}
		out = use
	default:
		code, valid, err := broker.AgentCredentialTOTP(runID, node, id)
		if err != nil {
			return fail(prompts.Message(l, err))
		}
		out = map[string]any{"code": code, "validSeconds": valid}
	}
	data, err := json.Marshal(out)
	if err != nil {
		return fail(prompts.Message(l, err))
	}
	return string(data), false
}

// ErrCredentialUnavailable answers a credential the scope cannot see, the
// same way as one that does not exist.
var ErrCredentialUnavailable = prompts.NewError(prompts.CredentialUnavailable, nil)

func credentialTools(l lang.Tag) []map[string]any {
	d := func(key prompts.Key) string { return prompts.Text(l, key, nil) }
	idSchema := map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"id"},
		"properties": map[string]any{"id": map[string]any{"type": "string", "description": d(prompts.CredentialToolID)}},
	}
	return []map[string]any{
		{
			"name":        listCredentialsTool,
			"description": d(prompts.CredentialToolList),
			"annotations": map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
			"inputSchema": map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
		},
		{
			"name":        useCredentialTool,
			"description": d(prompts.CredentialToolUse),
			"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
			"inputSchema": idSchema,
		},
		{
			"name":        getTOTPTool,
			"description": d(prompts.CredentialToolOTP),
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
