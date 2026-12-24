package tools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	artifactmsg "github.com/cocofhu/grasp/plugins/artifact/messages"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

type artifactActions struct {
	Host
}

// Omitted optional strings keep their default. JSON null is not a string.
func optionalText(args map[string]any, key string) (string, bool) {
	raw, exists := args[key]
	value, ok := raw.(string)
	return value, !exists || ok
}

func (a artifactActions) uploadImageArtifact(ctx context.Context, c toolapi.Invocation) (string, bool) {
	name, _ := c.Arguments["name"].(string)
	content, _ := c.Arguments["content"].(string)
	content = strings.TrimSpace(content)
	id, err := a.save(ctx, c, name, content, "image", true)
	if err != nil {
		return "upload_image_artifact failed: " + i18n.Message(i18n.EN, err), true
	}
	return fmt.Sprintf("ok: uploaded image artifact %q (id=%s)", name, id), false
}

func (a artifactActions) writeArtifact(ctx context.Context, c toolapi.Invocation) (string, bool) {
	name, _ := c.Arguments["name"].(string)
	if strings.TrimSpace(name) == "" {
		return "error: 'name' is required", true
	}
	content, ok := c.Arguments["content"].(string)
	if !ok {
		return "write_artifact failed: content must be a string", true
	}
	kind, ok := optionalText(c.Arguments, "kind")
	if !ok {
		return "write_artifact failed: kind must be a string", true
	}
	id, err := a.save(ctx, c, name, content, kind, false)
	if err != nil {
		return "write_artifact failed: " + i18n.Message(i18n.EN, err), true
	}
	return fmt.Sprintf("ok: wrote artifact %q (id=%s)", name, id), false
}

func (a artifactActions) save(ctx context.Context, c toolapi.Invocation, name, content, kind string, image bool) (string, error) {
	access, err := a.ArtifactAccess(c.SessionID, c.Token)
	if err != nil {
		return "", err
	}
	if access.Store == nil {
		return "", toolregistry.ErrArtifactNotFound
	}
	if image {
		if err := validateImage(name, content); err != nil {
			return "", err
		}
	} else if kind, err = resolveWriteArtifactKind(name, kind); err != nil {
		return "", err
	}
	// Once accepted, a version write finishes atomically even on disconnect.
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return access.Save(ctx, c.SessionID, name, kind, content)
}

func validateImage(name, content string) error {
	if strings.TrimSpace(name) == "" {
		return i18n.NewError(artifactmsg.McpArtifactNameEmpty, nil)
	}
	if content == "" {
		return i18n.NewError(artifactmsg.McpImageUploadEmpty, nil)
	}
	raw, err := base64.StdEncoding.DecodeString(content)
	if err != nil {
		return i18n.NewError(artifactmsg.McpImageUploadNotBase64, nil)
	}
	if mime := http.DetectContentType(raw); !strings.HasPrefix(mime, "image/") {
		return i18n.NewError(artifactmsg.McpImageUploadNotImage, i18n.Args{"MIME": mime})
	}
	return nil
}

func (a artifactActions) readArtifact(ctx context.Context, c toolapi.Invocation) (string, bool) {
	content, err := a.read(ctx, c)
	if err != nil {
		return "read_artifact failed: " + i18n.Message(i18n.EN, err), true
	}
	return content, false
}

func (a artifactActions) read(ctx context.Context, c toolapi.Invocation) (string, error) {
	access, err := a.ArtifactAccess(c.SessionID, c.Token)
	if err != nil {
		return "", err
	}
	if access.Store == nil {
		return "", toolregistry.ErrArtifactNotFound
	}
	name, _ := c.Arguments["name"].(string)
	if strings.TrimSpace(name) == "" {
		return "", errors.New("artifact name is required")
	}
	item, found, err := access.Store.GetRecord(ctx, c.SessionID, name)
	if err != nil {
		return "", errors.New("artifact storage unavailable")
	}
	if !found {
		return "", errors.New("mcp: artifact not found")
	}
	if file, binary := toolregistry.BinaryAttachment(item); binary {
		encoded, err := json.Marshal(file)
		return string(encoded), err
	}
	return item.Content, nil
}

func (a artifactActions) listArtifacts(ctx context.Context, c toolapi.Invocation) (string, bool) {
	access, err := a.ArtifactAccess(c.SessionID, c.Token)
	if err == nil && access.Store == nil {
		err = toolregistry.ErrArtifactNotFound
	}
	var data []byte
	if err == nil {
		items, listErr := access.Store.List(ctx, c.SessionID)
		if listErr != nil {
			return "list_artifacts failed: artifact storage unavailable", true
		}
		data, err = json.Marshal(items)
	}
	if err != nil {
		return "list_artifacts failed: " + i18n.Message(i18n.EN, err), true
	}
	return string(data), false
}

func (a artifactActions) setPreview(ctx context.Context, c toolapi.Invocation) (string, bool) {
	access, err := a.ArtifactAccess(c.SessionID, c.Token)
	if err != nil {
		return "set_artifact_preview failed: " + i18n.Message(i18n.EN, err), true
	}
	name, _ := c.Arguments["name"].(string)
	if strings.TrimSpace(name) == "" {
		return "set_artifact_preview failed: 'name' is required", true
	}
	if access.Store == nil {
		return i18n.Text(i18n.EN, artifactmsg.McpArtifactPreviewConversationUnavailable, nil), true
	}
	_, ok, err := access.Store.GetRecord(ctx, c.SessionID, name)
	if err != nil {
		return "set_artifact_preview failed: artifact storage unavailable", true
	}
	if !ok {
		return i18n.Text(i18n.EN, artifactmsg.McpArtifactPreviewMissing, i18n.Args{"Name": name}), true
	}
	if access.Pin == nil {
		return i18n.Text(i18n.EN, artifactmsg.McpArtifactPreviewConversationUnavailable, nil), true
	}
	if err := access.Pin(ctx, c.SessionID, name); err != nil {
		return "set_artifact_preview failed: " + i18n.Message(i18n.EN, err), true
	}
	return i18n.Text(i18n.EN, artifactmsg.McpArtifactPreviewOk, i18n.Args{"Name": name}), false
}
