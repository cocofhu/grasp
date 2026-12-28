package tools

import (
	"context"
	"errors"
	"strings"
	"testing"

	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	toolregistry "github.com/cocofhu/grasp/plugins/mcp/api"
)

type shareStore struct {
	toolregistry.ArtifactStore
	shared bool
	kind   string
	reader *revisionReader
}

type revisionReader struct {
	*strings.Reader
	closed bool
}

func (r *revisionReader) Close() error {
	r.closed = true
	return nil
}

func (s *shareStore) ShareArtifact(_ context.Context, session, token, target string, ref attachments.FileRef, revoke bool) error {
	if session != "A" || token != "current" || target != "B" || ref.ID != "file" || ref.Revision != 2 {
		return errors.New("private details")
	}
	s.shared = !revoke
	return nil
}

func (s *shareStore) OpenSessionFile(_ context.Context, id string, ref attachments.FileRef) (attachments.File, error) {
	if !s.shared || id != "B" || ref.ID != "file" || ref.Revision != 2 {
		return attachments.File{}, errors.New("private details")
	}
	s.reader = &revisionReader{Reader: strings.NewReader("v2 body")}
	return attachments.File{Artifact: attachments.Artifact{ID: ref.ID, Revision: ref.Revision, Kind: s.kind}, Reader: s.reader}, nil
}

func TestShareAndReadVersion(t *testing.T) {
	store := &shareStore{kind: "text"}
	a := Inputs{Store: store}
	ctx := t.Context()
	grant := toolapi.Invocation{SessionID: "A", Token: "current", Arguments: map[string]any{"artifact_id": "file", "revision": 2, "target_session_id": "B"}}
	read := toolapi.Invocation{SessionID: "B", Arguments: map[string]any{"artifact_id": "file", "revision": 2}}
	for _, bad := range []toolapi.Invocation{read, {Restricted: true, Arguments: grant.Arguments}, {SessionID: "A", Token: "revoked", Arguments: grant.Arguments}} {
		if result, failed := a.shareArtifact(ctx, bad); !failed || store.shared || strings.Contains(result, "private details") {
			t.Fatalf("unexpected grant: %s", result)
		}
	}
	if result, failed := a.shareArtifact(ctx, grant); failed || !store.shared || !strings.Contains(result, `"shared":true`) {
		t.Fatal(result)
	}
	for _, invalid := range []toolapi.Invocation{
		{SessionID: "B", Arguments: map[string]any{"artifact_id": "file"}},
		{SessionID: "B", Arguments: map[string]any{"name": "local", "revision": 2}},
		{SessionID: "B", Arguments: read.Arguments, Restricted: true},
	} {
		if _, failed := a.readArtifact(ctx, invalid); !failed || store.reader != nil {
			t.Fatal("invalid request opened a stream")
		}
	}
	if text, failed := a.readArtifact(ctx, read); failed || text != "v2 body" || !store.reader.closed {
		t.Fatalf("text: %s", text)
	}
	store.kind = string(attachments.ArtifactKindPDF)
	if meta, failed := a.readArtifact(ctx, read); failed || !strings.Contains(meta, `"revision":2`) || strings.Contains(meta, "v2 body") || !store.reader.closed {
		t.Fatalf("binary: %s", meta)
	}
	grant.Arguments["revoke"] = true
	if result, failed := a.shareArtifact(ctx, grant); failed || store.shared || !strings.Contains(result, `"shared":false`) {
		t.Fatal(result)
	}
	if result, failed := a.readArtifact(ctx, read); !failed || strings.Contains(result, "private details") {
		t.Fatalf("revoked: %s", result)
	}
}
