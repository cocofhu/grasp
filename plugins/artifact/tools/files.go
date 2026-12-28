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
	operationProperty  = "operation_id"
)

type artifactInput struct {
	id        string
	caption   string
	operation string
	rev       int // Zero is reserved for an omitted revision (latest).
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
		case operationProperty:
			if !send {
				return in, false
			}
			in.operation, ok = value.(string)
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
	if id, suffix, found := strings.Cut(in.id, "@"); found {
		revision, err := strconv.Atoi(suffix)
		if in.rev != 0 || err != nil || revision < 1 || strconv.Itoa(revision) != suffix {
			return in, false
		}
		in.id, in.rev = id, revision
	}
	return in, strings.TrimSpace(in.id) != "" && (!send || in.rev > 0 && strings.TrimSpace(in.operation) != "")
}

func (a Inputs) sendArtifact(ctx context.Context, c toolapi.Invocation) (string, bool) {
	if c.Restricted || a.Files == nil {
		return "file delivery is unavailable", true
	}
	if c.Body != nil {
		return a.upload(ctx, c, true)
	}
	in, valid := decodeArtifact(c.Arguments, true)
	if !valid {
		return "send_artifact requires operation_id and a Runner path or a fixed version ID in artifact_id", true
	}
	if a.Store == nil {
		return "artifact metadata is unavailable", true
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	ok, err := a.Store.LocalArtifact(ctx, c.SessionID, in.id)
	if err != nil {
		return "send_artifact failed: artifact storage unavailable", true
	}
	if !ok {
		return "artifact not found or not readable in current scope", true
	}
	file, err := a.Files.SendExisting(ctx, c.SessionID, toolregistry.ArtifactRef{ID: in.id, Revision: in.rev}, in.operation, in.caption)
	if err != nil {
		return "send_artifact failed: " + i18n.Message(i18n.EN, err), true
	}
	body, err := json.Marshal(receipt(file, ""))
	if err != nil {
		return err.Error(), true
	}
	return string(body), false
}

// A version ID is an address, never an access grant. Storage and the
// Runner still resolve and authorize an exact (artifact, revision) pair.
func versionID(id string, revision int) string {
	return id + "@" + strconv.Itoa(revision)
}

type artifactReceipt struct {
	toolregistry.DeliveredFile
	VersionID string `json:"versionId"`
	SHA256    string `json:"sha256,omitempty"`
}

func receipt(file toolregistry.DeliveredFile, digest string) artifactReceipt {
	return artifactReceipt{file, versionID(file.ArtifactID, file.Revision), digest}
}
