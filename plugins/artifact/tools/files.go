package tools

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

const (
	artifactIDProperty = "artifact_id"
	captionProperty    = "caption"
	pathProperty       = "path"
	nameProperty       = "name"
	revisionProperty   = "revision"
)

type artifactInput struct {
	id      string
	caption string
	rev     int // Zero is reserved for an omitted revision (latest).
}

// The wire decoder keeps the number literal so a revision outside the
// float64 exact range cannot be rounded to a different file version.
func decodeArtifact(args map[string]any, send bool) (artifactInput, bool) {
	var in artifactInput
	for key, value := range args {
		var ok bool
		switch key {
		case artifactIDProperty:
			in.id, ok = value.(string)
		case captionProperty:
			if !send {
				return in, false
			}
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
	return in, strings.TrimSpace(in.id) != ""
}

type localFileInput struct{ path, name, caption string }

func decodeLocalFile(args map[string]any, send bool) (localFileInput, bool) {
	var in localFileInput
	for key, raw := range args {
		value, ok := raw.(string)
		if !ok {
			return in, false
		}
		switch key {
		case pathProperty:
			in.path = value
		case nameProperty:
			in.name = value
		case captionProperty:
			if !send {
				return in, false
			}
			in.caption = value
		default:
			return in, false
		}
	}
	return in, strings.TrimSpace(in.path) != ""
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
		case "upload_file_artifact", "send_file":
			in, valid := decodeLocalFile(args, name == "send_file")
			if !valid {
				return string(name) + " requires a path and string file parameters", true
			}
			if name == "send_file" {
				file, err = files.SendFile(ctx, c.SessionID, in.path, in.name, in.caption)
			} else {
				file, err = files.Import(ctx, c.SessionID, in.path, in.name)
			}
		case "send_artifact":
			in, valid := decodeArtifact(args, true)
			if !valid {
				return "send_artifact requires an artifact_id string and optional positive integer revision and string caption", true
			}
			if access.Store == nil {
				return "artifact metadata is unavailable", true
			}
			sessionID, ok, lookupErr := access.Store.ArtifactSession(ctx, in.id)
			if lookupErr != nil {
				return "send_artifact failed: artifact storage unavailable", true
			}
			if !ok || sessionID != c.SessionID {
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
