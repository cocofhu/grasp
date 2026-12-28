package artifact_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	toolapi "github.com/cocofhu/grasp/plugins/agent/api/tool"
	"github.com/cocofhu/grasp/plugins/artifact/artifacttest"
	"github.com/cocofhu/grasp/plugins/artifact/tools"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

// Only the version-specific grant and saved handle are doubles. Use real
// version storage and file streams for both ways to select the revision.
type versionAccess struct {
	attachments.Service
	ref               attachments.FileRef
	granted, attached bool
	opens             int
}

func (s *versionAccess) CanGetArtifact(ctx context.Context, chat string, ref attachments.FileRef, byReference bool) error {
	if chat == "B" && ref == s.ref && (byReference && s.attached || !byReference && s.granted) {
		return nil
	}
	return s.Service.CanGetArtifact(ctx, chat, ref, byReference)
}

func (s *versionAccess) AttachedFile(_ context.Context, chat, id string) (attachments.FileRef, error) {
	if chat == "B" && id == "pinned" && s.attached {
		return s.ref, nil
	}
	return attachments.FileRef{}, attachments.ErrNotFound
}

func (s *versionAccess) OpenFile(ctx context.Context, ref attachments.FileRef) (attachments.File, error) {
	s.opens++
	return s.Service.OpenFile(ctx, ref)
}

func TestGetArtifactPinnedRevisionAndIndependentGrants(t *testing.T) {
	ctx := t.Context()
	store := &versionAccess{Service: artifacttest.New(t, databasetest.TemporarySQLite(t), 0).API()}
	var get toolapi.Handler
	for _, tool := range tools.Bind(tools.Inputs{Store: store, References: store}) {
		if tool.Name == "get_artifact" {
			get = tool.Call
		}
	}
	if get == nil {
		t.Fatal("get_artifact is not registered")
	}
	const old = "fixed\x00bytes"
	for i, body := range []string{"one", old, "three"} {
		item, err := store.SaveFile(ctx, "A", "report.bin", strings.NewReader(body))
		if err != nil || item.Revision != i+1 {
			t.Fatal(item, err)
		}
		if i == 1 {
			store.ref = attachments.FileRef{ID: item.ID, Revision: 2}
			store.granted = true
		}
	}
	exact := map[string]any{"artifact_id": store.ref.ID, "revision": 2}
	pinned := map[string]any{"ref": "pinned"}
	check := func(chat string, args map[string]any, allowed bool) {
		t.Helper()
		before := store.opens
		call := toolapi.Invocation{SessionID: chat, Arguments: args}
		meta, bad := get(ctx, call)
		if bad == allowed || store.opens != before {
			t.Fatalf("metadata %s %v: %q, opens %d", chat, args, meta, store.opens)
		}
		var data strings.Builder
		call.Download = func(r io.Reader, n int64) error {
			if n != int64(len(old)) {
				t.Fatalf("size %d", n)
			}
			_, err := io.Copy(&data, r)
			return err
		}
		body, bad := get(ctx, call)
		if bad == allowed || body != meta {
			t.Fatalf("stream %s %v: %q", chat, args, body)
		}
		if !allowed {
			if data.Len() != 0 || store.opens != before || strings.Contains(meta, "report.bin") {
				t.Fatal("unauthorized bytes or metadata")
			}
			return
		}
		var file struct {
			ArtifactID, Name, SHA256 string
			Revision, SizeBytes      int
		}
		if json.Unmarshal([]byte(meta), &file) != nil || file.ArtifactID != store.ref.ID || file.Revision != 2 || file.Name != "report.bin" || file.SizeBytes != len(old) || file.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(old))) || data.String() != old || store.opens != before+1 {
			t.Fatalf("unexpected version: %s %q", meta, data.String())
		}
	}
	check("A", exact, true)
	check("B", exact, true)
	check("B", map[string]any{"artifact_id": store.ref.ID, "revision": 3}, false)
	check("C", exact, false)
	store.granted = false
	check("B", exact, false)
	check("B", pinned, false)
	store.attached = true
	check("B", pinned, true)
	check("C", pinned, false)
	check("B", map[string]any{"ref": "pinned", "revision": 3}, false)
	check("B", map[string]any{"ref": "pinned", "artifact_id": store.ref.ID}, false)
	store.attached = false
	check("B", pinned, false)
	for _, args := range []map[string]any{
		{"name": "report.bin"}, {"artifact_id": store.ref.ID}, {"artifact_id": store.ref.ID, "revision": 4},
		{"artifact_id": store.ref.ID, "revision": 0}, {"artifact_id": store.ref.ID, "revision": json.Number("2.00000000000000001")},
		{"artifact_id": store.ref.ID, "revision": 2, "session_id": "B"},
	} {
		check("A", args, false)
	}
}

func TestGetArtifactImageAfterFileReplacement(t *testing.T) {
	ctx := t.Context()
	store := artifacttest.New(t, databasetest.TemporarySQLite(t), 0).API()
	const raw = "\x89PNG\r\n\x1a\n"
	id, err := store.Save(ctx, "A", "plot.png", "image", "iVBORw0KGgo=")
	if err != nil {
		t.Fatal(err)
	}
	ref := attachments.FileRef{ID: id, Revision: 1}
	check := func() {
		t.Helper()
		file, err := store.DescribeFile(ctx, ref)
		if err != nil || file.ID != id || file.Revision != 1 || file.SizeBytes != len(raw) || file.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(raw))) {
			t.Fatalf("wrong image metadata: size=%d digest=%s err=%v", file.SizeBytes, file.SHA256, err)
		}
	}
	check()
	if _, err := store.SaveFile(ctx, "A", "plot.png", strings.NewReader("new payload")); err != nil {
		t.Fatal(err)
	}
	check()
}
