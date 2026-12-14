package artifacttest

import (
	"context"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/cocofhu/grasp/internal/artifact/api"
	"github.com/cocofhu/grasp/internal/models"
)

// Store is the subset of the artifact API exercised by RunContract.
type Store interface {
	readStore
	writeStore
	api.Files
}

type readStore interface {
	LookupContent(ctx context.Context, runID, name string) (string, bool, error)
	GetRecord(ctx context.Context, runID, name string) (api.Artifact, bool)
	Get(ctx context.Context, runID, name string) (string, bool)
	GetByID(ctx context.Context, id string) (api.Artifact, bool)
	ByRun(ctx context.Context, runID string) []api.Artifact
	List(ctx context.Context, runID string) []api.Info
	ListVersions(ctx context.Context, id string) []api.Version
	GetVersion(ctx context.Context, id string, revision int) (api.Version, bool)
}

type writeStore interface {
	Save(ctx context.Context, runID, nodeID, name, kind, content string) (string, error)
	SaveFile(ctx context.Context, runID, nodeID, name, sessionID string, reader io.Reader) (api.Artifact, error)
	Delete(ctx context.Context, runID, name string) error
	DeleteByID(ctx context.Context, id string) error
}

const (
	activeRun         = "contract-active"
	terminalRun       = "contract-terminal"
	fileLimit   int64 = 64
)

// RunContract gives each case a fresh store. The factory receives the file size
// limit and the fixture run IDs, with true indicating a terminal run.
func RunContract(t *testing.T, open func(*testing.T, int64, map[string]bool) Store) {
	t.Helper()
	for _, scenario := range []struct {
		name string
		test func(*testing.T, Store)
	}{
		{"revisions", checkRevisions},
		{"missing", checkMissing},
		{"reserved_names", checkReservedNames},
		{"seekable_file_revisions", checkFileRevisions},
		{"failed_save_preserves_revision", checkFailedSave},
		{"deletion", checkDeletion},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			store := open(t, fileLimit, map[string]bool{activeRun: false, terminalRun: true})
			scenario.test(t, store)
		})
	}
}

func save(t *testing.T, store Store, run, node, name, kind, content string) string {
	t.Helper()
	id, err := store.Save(t.Context(), run, node, name, kind, content)
	if err != nil || id == "" {
		t.Fatalf("Save(%q) = %q, %v", name, id, err)
	}
	return id
}

func checkRevisions(t *testing.T, store Store) {
	ctx := t.Context()
	const name, updated = "result.txt", "updated"
	id := save(t, store, activeRun, "first", name, "text", "original")
	for _, change := range []struct {
		node, kind, content string
		revision            int
	}{
		{"first", "text", "original", 1},
		{"second", "text", updated, 2},
		{"third", "markdown", updated, 3},
	} {
		if got := save(t, store, activeRun, change.node, name, change.kind, change.content); got != id {
			t.Fatalf("Save changed ID from %q to %q", id, got)
		}
		row, ok := store.GetRecord(ctx, activeRun, name)
		if !ok || row.ID != id || row.Revision != change.revision ||
			row.Content != change.content || row.Kind != change.kind || row.NodeID != change.node {
			t.Fatalf("live revision %d = %+v, found=%v", change.revision, row, ok)
		}
	}
	versions := store.ListVersions(ctx, id)
	if len(versions) != 2 {
		t.Fatalf("archived revisions = %+v", versions)
	}
	for i, change := range []struct {
		node, content string
	}{
		{"first", "original"},
		{"second", updated},
	} {
		revision := i + 1
		if versions[i].Revision != revision || versions[i].Content != "" {
			t.Fatalf("archived revision list entry %d = %+v", revision, versions[i])
		}
		got, ok := store.GetVersion(ctx, id, revision)
		if !ok || got.ArtifactID != id || got.Revision != revision ||
			got.NodeID != change.node || got.Content != change.content {
			t.Fatalf("GetVersion(%d) = %+v, found=%v", revision, got, ok)
		}
	}
	if _, ok := store.GetVersion(ctx, id, 3); ok {
		t.Error("GetVersion returned the current revision as an archived snapshot")
	}
	if got, found, err := store.LookupContent(ctx, activeRun, name); err != nil || !found || got != updated {
		t.Fatalf("LookupContent = %q, %t, %v", got, found, err)
	}
	if got, ok := store.Get(ctx, activeRun, name); !ok || got != updated {
		t.Errorf("Get = %q, found=%v", got, ok)
	}
	if rows := store.ByRun(ctx, activeRun); len(rows) != 1 || rows[0].ID != id || rows[0].Content != "" {
		t.Errorf("ByRun = %+v", rows)
	}
}

func checkMissing(t *testing.T, store Store) {
	ctx := t.Context()
	const unknown = "absent"
	if record, ok := store.GetRecord(ctx, activeRun, unknown); ok || record != (api.Artifact{}) {
		t.Errorf("missing GetRecord = %+v, found=%v", record, ok)
	}
	if got, found, err := store.LookupContent(ctx, activeRun, unknown); err != nil || found || got != "" {
		t.Fatalf("missing LookupContent = %q, %t, %v", got, found, err)
	}
	if content, ok := store.Get(ctx, activeRun, unknown); ok || content != "" {
		t.Errorf("missing Get = %q, found=%v", content, ok)
	}
	if record, ok := store.GetByID(ctx, unknown); ok || record != (api.Artifact{}) {
		t.Errorf("missing GetByID = %+v, found=%v", record, ok)
	}
	if version, ok := store.GetVersion(ctx, unknown, 1); ok || version != (api.Version{}) {
		t.Errorf("missing GetVersion = %+v, found=%v", version, ok)
	}
	if list := store.List(ctx, activeRun); list == nil || len(list) != 0 {
		t.Errorf("empty List = %#v", list)
	}
	if list := store.ByRun(ctx, activeRun); list == nil || len(list) != 0 {
		t.Errorf("empty ByRun = %#v", list)
	}
	if versions := store.ListVersions(ctx, unknown); versions == nil || len(versions) != 0 {
		t.Errorf("empty ListVersions = %#v", versions)
	}
	requireMissingFile(t, store, api.FileRef{ID: unknown})
	if err := store.Delete(ctx, activeRun, unknown); err != nil {
		t.Errorf("Delete missing name: %v", err)
	}
	if err := store.DeleteByID(ctx, unknown); err == nil {
		t.Error("DeleteByID accepted a missing artifact")
	}

	save(t, store, activeRun, "writer", "empty.txt", "text", "")
	if content, ok := store.Get(ctx, activeRun, "empty.txt"); !ok || content != "" {
		t.Errorf("stored empty content = %q, found=%v", content, ok)
	}
}

func checkReservedNames(t *testing.T, store Store) {
	ctx := t.Context()
	id := save(t, store, activeRun, "writer", "plan.json", "json", "{}")
	if _, err := store.SaveFile(ctx, activeRun, "writer", "plan.json", "", strings.NewReader("[]")); err == nil {
		t.Error("SaveFile replaced a reserved contract artifact")
	}
	plan, ok := store.GetByID(ctx, id)
	if !ok || plan.Content != "{}" || plan.Revision != 1 || len(store.ListVersions(ctx, id)) != 0 {
		t.Fatalf("reserved artifact after rejected import = %+v, found=%v", plan, ok)
	}

	for _, name := range []string{"feedback_index.json", "feedback.old.json"} {
		hiddenID := save(t, store, activeRun, "writer", name, "json", "{}")
		if _, ok := store.GetRecord(ctx, activeRun, name); ok {
			t.Errorf("GetRecord exposed historical artifact %q", name)
		}
		if _, ok := store.GetByID(ctx, hiddenID); ok {
			t.Errorf("GetByID exposed historical artifact %q", name)
		}
		requireMissingFile(t, store, api.FileRef{ID: hiddenID})
	}
	if list := store.List(ctx, activeRun); len(list) != 1 || list[0].Name != "plan.json" {
		t.Errorf("List included hidden artifacts: %+v", list)
	}
	if list := store.ByRun(ctx, activeRun); len(list) != 1 || list[0].ID != id {
		t.Errorf("ByRun included hidden artifacts: %+v", list)
	}
}

func checkFileRevisions(t *testing.T, store Store) {
	ctx := t.Context()
	const (
		name   = "report.pdf"
		first  = "%PDF-1.7\noriginal report\n"
		second = "%PDF-1.7\nupdated report\n"
	)
	importFile := func(content string, revision int) api.Artifact {
		t.Helper()
		row, err := store.SaveFile(ctx, activeRun, "writer", name, "session", strings.NewReader(content))
		if err != nil || row.ID == "" || row.Content != "" || row.Revision != revision ||
			models.ArtifactKind(row.Kind) != models.ArtifactKindPDF || row.MimeType != "application/pdf" || row.SizeBytes != len(content) {
			t.Fatalf("SaveFile revision %d = %+v, %v", revision, row, err)
		}
		return row
	}
	initial := importFile(first, 1)
	same := importFile(first, 1)
	current := importFile(second, 2)
	if initial.ID != same.ID || initial.ID != current.ID {
		t.Fatalf("same-name file IDs = %q, %q, %q", initial.ID, same.ID, current.ID)
	}
	if versions := store.ListVersions(ctx, initial.ID); len(versions) != 1 || versions[0].Revision != 1 {
		t.Fatalf("file archive = %+v", versions)
	}

	for _, failure := range []struct {
		name   string
		reader io.Reader
	}{
		{"oversize", strings.NewReader(strings.Repeat("x", int(fileLimit)+1))},
		{"read error", io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(io.ErrUnexpectedEOF))},
	} {
		if _, err := store.SaveFile(ctx, activeRun, "writer", name, "session", failure.reader); err == nil {
			t.Errorf("%s upload succeeded", failure.name)
		}
	}
	if versions := store.ListVersions(ctx, initial.ID); len(versions) != 1 || versions[0].Revision != 1 {
		t.Fatalf("failed imports changed the archive: %+v", versions)
	}
	checkFile(t, store, api.FileRef{ID: initial.ID, Revision: 1}, 1, first)
	checkFile(t, store, api.FileRef{ID: initial.ID}, 2, second)
	requireMissingFile(t, store, api.FileRef{ID: initial.ID, Revision: 3})
}

func checkFile(t *testing.T, store Store, ref api.FileRef, revision int, content string) {
	t.Helper()
	file, err := store.OpenFile(t.Context(), ref)
	if err != nil || file.Reader == nil {
		t.Fatalf("OpenFile(%+v) = %+v, %v", ref, file.Artifact, err)
	}
	defer func() {
		if err := file.Reader.Close(); err != nil {
			t.Errorf("Close(%+v): %v", ref, err)
		}
	}()
	if file.Artifact.Revision != revision || file.MimeType != "application/pdf" ||
		file.SHA256 != fileDigest(content) || file.Artifact.SizeBytes != len(content) {
		t.Errorf("download metadata = %+v, MIME=%q digest=%q", file.Artifact, file.MimeType, file.SHA256)
	}
	if offset, err := file.Reader.Seek(-4, io.SeekEnd); err != nil || offset != int64(len(content)-4) {
		t.Fatalf("Seek from end = %d, %v", offset, err)
	}
	tail, err := io.ReadAll(file.Reader)
	if err != nil || string(tail) != content[len(content)-4:] {
		t.Errorf("range from end = %q, %v", tail, err)
	}
	if offset, err := file.Reader.Seek(0, io.SeekStart); err != nil || offset != 0 {
		t.Fatalf("rewind = %d, %v", offset, err)
	}
	all, err := io.ReadAll(file.Reader)
	if err != nil || string(all) != content {
		t.Errorf("rewound file = %q, %v", all, err)
	}
}

func requireMissingFile(t *testing.T, store Store, ref api.FileRef) {
	t.Helper()
	file, err := store.OpenFile(t.Context(), ref)
	if file.Reader != nil {
		_ = file.Reader.Close()
	}
	if err == nil {
		t.Errorf("OpenFile(%+v) succeeded for an unavailable revision", ref)
	}
}

func checkFailedSave(t *testing.T, store Store) {
	ctx := t.Context()
	const (
		name            = "photo.png"
		originalNode    = "original"
		originalContent = "unchanged"
		textKind        = string(models.ArtifactKindText)
	)
	id := save(t, store, activeRun, originalNode, name, textKind, originalContent)
	if _, err := store.Save(ctx, activeRun, "replacement", name, "image", "not-base64%%%"); err == nil {
		t.Error("Save accepted invalid image bytes")
	}
	row, ok := store.GetByID(ctx, id)
	if !ok || row.Revision != 1 || row.NodeID != originalNode || models.ArtifactKind(row.Kind) != models.ArtifactKindText || row.Content != originalContent {
		t.Fatalf("failed save changed the live row: %+v, found=%v", row, ok)
	}
	if archived := store.ListVersions(ctx, id); len(archived) != 0 {
		t.Errorf("failed save archived a revision: %+v", archived)
	}
	if got := save(t, store, activeRun, "valid", name, "text", "replacement"); got != id {
		t.Errorf("valid retry changed ID from %q to %q", id, got)
	}
	if row, ok := store.GetByID(ctx, id); !ok || row.Revision != 2 {
		t.Errorf("valid retry revision = %+v, found=%v", row, ok)
	}
}

func checkDeletion(t *testing.T, store Store) {
	ctx := t.Context()
	const name = "result.txt"
	save(t, store, activeRun, "writer", name, "text", "active original")
	active := save(t, store, activeRun, "writer", name, "text", "active updated")
	save(t, store, terminalRun, "writer", name, "text", "terminal original")
	terminal := save(t, store, terminalRun, "writer", name, "text", "terminal updated")
	if active == terminal {
		t.Fatal("same-name artifacts in different runs share an ID")
	}
	if err := store.DeleteByID(ctx, active); err == nil {
		t.Error("DeleteByID removed an artifact for an active run")
	}
	if row, ok := store.GetByID(ctx, active); !ok || row.Revision != 2 || row.Content != "active updated" {
		t.Fatalf("rejected deletion changed the active artifact: %+v, found=%v", row, ok)
	}
	if err := store.DeleteByID(ctx, terminal); err != nil {
		t.Fatalf("DeleteByID terminal artifact: %v", err)
	}
	requireDeleted(t, store, terminal)
	if versions := store.ListVersions(ctx, active); len(versions) != 1 || versions[0].Revision != 1 {
		t.Errorf("deleting another run changed active revisions: %+v", versions)
	}
	if err := store.Delete(ctx, activeRun, name); err != nil {
		t.Fatalf("Delete by run and name: %v", err)
	}
	requireDeleted(t, store, active)
	if err := store.Delete(ctx, activeRun, name); err != nil {
		t.Errorf("repeated Delete by run and name: %v", err)
	}
	orphan := save(t, store, "missing-run", "writer", name, "text", "orphaned")
	if err := store.DeleteByID(ctx, orphan); err != nil {
		t.Fatalf("DeleteByID orphan artifact: %v", err)
	}
	requireDeleted(t, store, orphan)
}

func requireDeleted(t *testing.T, store Store, id string) {
	t.Helper()
	if row, ok := store.GetByID(t.Context(), id); ok {
		t.Errorf("deleted live artifact remains: %+v", row)
	}
	if rows := store.ListVersions(t.Context(), id); len(rows) != 0 {
		t.Errorf("deleted revisions remain: %+v", rows)
	}
}
