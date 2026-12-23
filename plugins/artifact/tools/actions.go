package tools

import (
	"context"
	"fmt"

	"github.com/cocofhu/grasp/kernel/i18n"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
)

type artifactActions struct {
	Host
	Inputs
}

func argument(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func (a artifactActions) uploadImageArtifact(_ context.Context, c toolapi.Invocation) (string, bool) {
	name := argument(c.Arguments["name"])
	if name == "" {
		return "error: 'name' is required", true
	}
	id, err := a.UploadImageArtifact(c.SessionID, c.Token, name, argument(c.Arguments["content"]))
	if err != nil {
		return "upload_image_artifact failed: " + i18n.Message(i18n.EN, err), true
	}
	return fmt.Sprintf("ok: uploaded image artifact %q (id=%s)", name, id), false
}

func (a artifactActions) writeArtifact(ctx context.Context, c toolapi.Invocation) (string, bool) {
	name := argument(c.Arguments["name"])
	if name == "" {
		return "error: 'name' is required", true
	}
	content, kind := argument(c.Arguments["content"]), argument(c.Arguments["kind"])
	var id string
	var err error
	if a.Service == nil {
		// Standalone hosts supply a session-scoped store without project assembly.
		id, err = a.WriteArtifact(c.SessionID, c.Token, name, content, kind)
	} else if kind, err = a.ResolveArtifactKind(name, kind); err == nil {
		id, err = a.Service.Save(ctx, c.SessionID, name, kind, content)
	}
	if err != nil {
		return "write_artifact failed: " + i18n.Message(i18n.EN, err), true
	}
	return fmt.Sprintf("ok: wrote artifact %q (id=%s)", name, id), false
}

func (a artifactActions) readArtifact(_ context.Context, c toolapi.Invocation) (string, bool) {
	content, err := a.ReadArtifact(c.SessionID, c.Token, argument(c.Arguments["name"]))
	if err != nil {
		return "read_artifact failed: " + i18n.Message(i18n.EN, err), true
	}
	return content, false
}

func (a artifactActions) listArtifacts(_ context.Context, c toolapi.Invocation) (string, bool) {
	body, err := a.ArtifactListJSON(c.SessionID, c.Token)
	if err != nil {
		return "list_artifacts failed: " + i18n.Message(i18n.EN, err), true
	}
	return body, false
}
