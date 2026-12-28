package tools

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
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

func (s *shareStore) CanGetArtifact(_ context.Context, id string, ref attachments.FileRef, byReference bool) error {
	if !s.shared || byReference || id != "B" || ref.ID != "file" || ref.Revision != 2 {
		return attachments.ErrNotFound
	}
	return nil
}

func (*shareStore) ArtifactSession(_ context.Context, id string) (string, bool, error) {
	return "A", id == "file", nil
}

func (s *shareStore) DescribeFile(_ context.Context, ref attachments.FileRef) (attachments.Artifact, error) {
	return attachments.Artifact{ID: ref.ID, Revision: ref.Revision, Name: "doc", Kind: s.kind, SizeBytes: 7, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("v2 body")))}, nil
}

func (s *shareStore) OpenFile(ctx context.Context, ref attachments.FileRef) (attachments.File, error) {
	if err := s.CanGetArtifact(ctx, "B", ref, false); err != nil {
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
		if _, failed := a.getArtifact(ctx, invalid); !failed || store.reader != nil {
			t.Fatal("invalid request opened a stream")
		}
	}
	for _, kind := range []string{"text", string(attachments.ArtifactKindPDF)} {
		store.kind = kind
		store.reader = nil
		meta, failed := a.getArtifact(ctx, read)
		if failed || !strings.Contains(meta, `"revision":2`) || strings.Contains(meta, "v2 body") || store.reader != nil {
			t.Fatalf("metadata: %s", meta)
		}
		var body strings.Builder
		stream := read
		stream.Download = func(r io.Reader, n int64) error {
			copied, err := io.Copy(&body, r)
			if copied != n {
				t.Fatal("wrong download size")
			}
			return err
		}
		result, failed := a.getArtifact(ctx, stream)
		if failed || result != meta || body.String() != "v2 body" || store.reader == nil || !store.reader.closed {
			t.Fatalf("stream: %s", result)
		}
	}
	grant.Arguments["revoke"] = true
	if result, failed := a.shareArtifact(ctx, grant); failed || store.shared || !strings.Contains(result, `"shared":false`) {
		t.Fatal(result)
	}
	if result, failed := a.getArtifact(ctx, read); !failed || strings.Contains(result, "private details") {
		t.Fatalf("revoked: %s", result)
	}
}
