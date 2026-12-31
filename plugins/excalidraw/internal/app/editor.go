// Package app keeps both transports on the same conditional write path.
package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"

	apperr "github.com/cocofhu/grasp/kernel/errors"
	artifactapi "github.com/cocofhu/grasp/plugins/artifact/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/excalidraw/api"
)

const sceneType = "excalidraw"

type Editor struct{ Writer artifactapi.Writer }

// Use the same case-sensitive keys as the browser reader. A successful
// save must not leave the viewer with a missing or remote image source.
func validScene(raw json.RawMessage) bool {
	var scene map[string]any
	if json.Unmarshal(raw, &scene) != nil || scene["type"] != sceneType {
		return false
	}
	elements, ok := scene["elements"].([]any)
	if !ok {
		return false
	}
	for _, item := range elements {
		element, _ := item.(map[string]any)
		kind, _ := element["type"].(string)
		if kind == "" {
			return false
		}
	}
	if scene["files"] == nil {
		return true
	}
	files, ok := scene["files"].(map[string]any)
	if !ok {
		return false
	}
	for _, item := range files {
		file, _ := item.(map[string]any)
		source, _ := file["dataURL"].(string)
		if !strings.HasPrefix(source, "data:image/") {
			return false
		}
	}
	return true
}

func change(doc api.Document) (artifactapi.Change, error) {
	invalid := apperr.New(http.StatusBadRequest, apperr.InvalidRequestBody, "invalid Excalidraw document", nil)
	if len(doc.Scene) > api.MaxSceneBytes || len(doc.Name) > 255 || strings.ContainsAny(doc.Name, "/\\\x00\r\n") || strings.Contains(doc.Name, "..") ||
		!strings.HasSuffix(strings.ToLower(doc.Name), ".excalidraw") || strings.TrimSpace(strings.TrimSuffix(strings.ToLower(doc.Name), ".excalidraw")) == "" ||
		!validScene(doc.Scene) {
		return artifactapi.Change{}, invalid
	}
	return artifactapi.Change{Name: doc.Name, ArtifactID: doc.ArtifactID, BaseRevision: doc.BaseRevision, Body: bytes.NewReader(doc.Scene)}, nil
}

func (e Editor) Save(ctx context.Context, session, user string, doc api.Document) (api.Receipt, error) {
	in, err := change(doc)
	if err != nil {
		return api.Receipt{}, err
	}
	return receipt(e.Writer.Write(ctx, session, user, in))
}

func (e Editor) SaveTurn(ctx context.Context, session string, doc api.Document) (api.Receipt, error) {
	in, err := change(doc)
	if err != nil {
		return api.Receipt{}, err
	}
	return receipt(e.Writer.WriteTurn(ctx, session, in))
}

func receipt(file attachments.ArtifactAttachment, err error) (api.Receipt, error) {
	if err != nil {
		return api.Receipt{}, err
	}
	return api.Receipt{ArtifactID: file.ArtifactID, Revision: file.Revision}, nil
}
