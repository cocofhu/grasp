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
	return a.upload(ctx, c, false)
}

func (a Inputs) upload(ctx context.Context, c toolapi.Invocation, send bool) (string, bool) {
	tool := "register_artifact"
	args := c.Arguments
	expected := 3
	var caption string
	if send {
		tool = "send_artifact"
		if value, present := args[captionProperty]; present {
			var ok bool
			caption, ok = value.(string)
			if !ok {
				return "send_artifact requires a string caption", true
			}
			expected++
		}
	}
	name, _ := args[nameProperty].(string)
	op, _ := args[operationProperty].(string)
	digest, _ := args["sha256"].(string)
	if len(args) != expected || strings.TrimSpace(name) == "" || strings.TrimSpace(op) == "" || len(digest) != 64 {
		return tool + " requires a file name, operation ID and SHA-256", true
	}
	if c.Size < 0 || c.Size > a.Files.MaxFileBytes() {
		return tool + " failed: file exceeds size limit", true
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	in := toolregistry.Registration{OperationID: op, Name: name, SHA256: digest, Size: c.Size, Body: c.Body}
	var file toolregistry.DeliveredFile
	var err error
	if send {
		file, err = a.Files.SendUpload(ctx, c.SessionID, in, caption)
	} else {
		file, err = a.Files.Register(ctx, c.SessionID, in)
	}
	if err != nil {
		return tool + " failed: check the file, original operation ID and current turn", true
	}
	body, err := json.Marshal(struct {
		toolregistry.DeliveredFile
		SHA256 string `json:"sha256"`
	}{file, digest})
	if err != nil {
		return tool + " failed: invalid receipt", true
	}
	return string(body), false
}
