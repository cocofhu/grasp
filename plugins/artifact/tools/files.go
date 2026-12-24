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

const (
	artifactIDProperty = "artifact_id"
	captionProperty    = "caption"
	revisionProperty   = "revision"
)

type sendArtifactInput struct {
	id      string
	caption string
	rev     int // Zero is reserved for an omitted revision (latest).
}

// The wire decoder keeps the number literal so a revision outside the
// float64 exact range cannot be rounded to a different file version.
func decodeSendArtifact(args map[string]any) (sendArtifactInput, bool) {
	var in sendArtifactInput
	for key, value := range args {
		var ok bool
		switch key {
		case artifactIDProperty:
			in.id, ok = value.(string)
		case captionProperty:
			in.caption, ok = value.(string)
		case revisionProperty:
			switch n := value.(type) {
			case json.Number:
				rev, err := strconv.Atoi(n.String())
				in.rev, ok = rev, err == nil && rev > 0
			case int:
				in.rev, ok = n, n > 0
			}
		}
		if !ok {
			return in, false
		}
	}
	return in, in.id != ""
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
			in, valid := decodeSendArtifact(args)
			if !valid {
				return "send_artifact requires an artifact_id string and optional positive integer revision and string caption", true
			}
			if access.Store == nil {
				return "artifact metadata is unavailable", true
			}
			item, ok, lookupErr := access.Store.GetByID(ctx, in.id)
			if lookupErr != nil {
				return "send_artifact failed: artifact storage unavailable", true
			}
			if !ok || item.SessionID != c.SessionID {
				return "artifact not found or not readable in current scope", true
			}
			file, err = files.SendExisting(ctx, c.SessionID, in.id, in.rev, in.caption)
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
