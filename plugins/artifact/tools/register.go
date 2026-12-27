package tools

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

// The Runner has already resolved the local path. Only its manifest and the
// authenticated binary request can reach the artifact store.
func (a Inputs) registerArtifact(ctx context.Context, c toolapi.Invocation) (string, bool) {
	if c.Restricted || c.Body == nil || a.Files == nil {
		return "artifact registration requires a Runner file stream", true
	}
	args := c.Arguments
	name, _ := args["name"].(string)
	op, _ := args["operation_id"].(string)
	digest, _ := args["sha256"].(string)
	if len(args) != 3 || strings.TrimSpace(name) == "" || strings.TrimSpace(op) == "" || len(digest) != 64 {
		return "register_artifact requires a file name, operation ID and SHA-256", true
	}
	if c.Size < 0 || c.Size > a.Files.MaxFileBytes() {
		return "register_artifact failed: file exceeds size limit", true
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	file, err := a.Files.Register(ctx, c.SessionID, toolregistry.Registration{OperationID: op, Name: name, SHA256: digest, Size: c.Size, Body: c.Body})
	if err != nil {
		return "register_artifact failed: check the file, original operation ID and current turn", true
	}
	body, err := json.Marshal(struct {
		toolregistry.DeliveredFile
		SHA256 string `json:"sha256"`
	}{file, digest})
	if err != nil {
		return "register_artifact failed: invalid receipt", true
	}
	return string(body), false
}
