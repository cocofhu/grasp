package tools

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

func revision(v any) int {
	switch value := v.(type) {
	case float64:
		return int(value)
	case int:
		return value
	case string:
		n, _ := strconv.Atoi(value)
		return n
	}
	return 0
}

func (a artifactActions) fileTool(name toolapi.ToolName) toolapi.Handler {
	return func(ctx context.Context, c toolapi.Invocation) (string, bool) {
		access, err := a.ArtifactAccess(c.SessionID, c.Token)
		if err != nil {
			return err.Error(), true
		}
		files := access.Files
		if files == nil {
			return "file delivery is unavailable", true
		}
		args := c.Arguments
		ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		var file toolregistry.DeliveredFile
		switch name {
		case "upload_file_artifact":
			file, err = files.Import(ctx, c.SessionID, argument(args["path"]), argument(args["name"]))
		case "send_file":
			file, err = files.SendFile(ctx, c.SessionID, argument(args["path"]), argument(args["name"]), argument(args["caption"]))
		case "send_artifact":
			rev := revision(args["revision"])
			if _, supplied := args["revision"]; supplied && rev < 1 {
				return "revision must be positive", true
			}
			if access.Store == nil {
				return "artifact metadata is unavailable", true
			}
			id := argument(args["artifact_id"])
			item, ok := access.Store.GetByID(ctx, id)
			if !ok || item.SessionID != c.SessionID {
				return "artifact not found or not readable in current scope", true
			}
			file, err = files.SendExisting(ctx, c.SessionID, id, rev, argument(args["caption"]))
		default:
			return "unknown file tool", true
		}
		if err != nil {
			return string(name) + " failed: " + i18n.Message(i18n.EN, err), true
		}
		body, err := json.Marshal(file)
		if err != nil {
			return err.Error(), true
		}
		return string(body), false
	}
}
