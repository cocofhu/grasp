package artifacttest

import (
	"context"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

// Store is the subset of the artifact API exercised by RunContract.
type Store interface {
	readStore
	writeStore
	attachments.Files
}

type readStore interface {
	LookupContent(ctx context.Context, sessionID, name string) (string, bool, error)
	GetRecord(ctx context.Context, sessionID, name string) (attachments.Artifact, bool, error)
	GetByID(ctx context.Context, id string) (attachments.Artifact, bool, error)
	BySession(ctx context.Context, sessionID string) ([]attachments.Artifact, error)
	List(ctx context.Context, sessionID string) ([]attachments.Info, error)
	ListVersions(ctx context.Context, id string) ([]attachments.Version, error)
	GetVersion(ctx context.Context, id string, revision int) (attachments.Version, bool, error)
}

type writeStore interface {
	Save(ctx context.Context, sessionID, name, kind, content string) (string, error)
	SaveFile(ctx context.Context, sessionID, name string, reader io.Reader) (attachments.Artifact, error)
	Delete(ctx context.Context, sessionID, name string) error
	DeleteByID(ctx context.Context, id string) error
}

const (
	activeSession       = "contract-active"
	closedSession       = "contract-terminal"
	fileLimit     int64 = 64
)

// RunContract gives each case a fresh store with the specified size limit.
func RunContract(t *testing.T, open func(*testing.T, int64) Store) {
	t.Helper()
	for _, scenario := range []struct {
		name string
		test func(*testing.T, Store)
	}{
		{"revisions", checkRevisions},
		{"missing", checkMissing},
		{"ordinary_names", checkOrdinaryNames},
		{"exact_file_names", checkExactFileNames},
		{"seekable_file_revisions", checkFileRevisions},
		{"failed_save_preserves_revision", checkFailedSave},
		{"deletion", checkDeletion},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			store := open(t, fileLimit)
			scenario.test(t, store)
		})
	}
}

func save(t *testing.T, store Store, session, name, kind, content string) string {
	t.Helper()
	id, err := store.Save(t.Context(), session, name, kind, content)
	if err != nil || id == "" {
		t.Fatalf("Save(%q) = %q, %v", name, id, err)
	}
	return id
}

func checkRevisions(t *testing.T, store Store) {
	ctx := t.Context()
	const name, updated = "result.txt", "updated"
	id := save(t, store, activeSession, name, "text", "original")
	for _, change := range []struct {
		kind, content string
		revision      int
	}{
		{"text", "original", 1},
		{"text", updated, 2},
		{"markdown", updated, 3},
	} {
		if got := save(t, store, activeSession, name, change.kind, change.content); got != id {
			t.Fatalf("Save changed ID from %q to %q", id, got)
		}
		row, ok, err := store.GetRecord(ctx, activeSession, name)
		if err != nil {
			t.Fatal(err)
		}
		if !ok || row.ID != id || row.Revision != change.revision ||
			row.Content != change.content || row.Kind != change.kind {
			t.Fatalf("live revision %d = %+v, found=%v", change.revision, row, ok)
		}
	}
	versions, err := store.ListVersions(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 2 {
		t.Fatalf("archived revisions = %+v", versions)
	}
	for i, change := range []struct {
		content string
	}{
		{"original"},
		{updated},
	} {
		revision := i + 1
		if versions[i].Revision != revision || versions[i].Content != "" {
			t.Fatalf("archived revision list entry %d = %+v", revision, versions[i])
		}
		got, ok, err := store.GetVersion(ctx, id, revision)
		if err != nil {
			t.Fatal(err)
		}
		if !ok || got.ArtifactID != id || got.Revision != revision ||
			got.Content != change.content {
			t.Fatalf("GetVersion(%d) = %+v, found=%v", revision, got, ok)
		}
	}
	if _, ok, err := store.GetVersion(ctx, id, 3); err != nil || ok {
		t.Error("GetVersion returned the current revision as an archived snapshot")
	}
	if got, found, err := store.LookupContent(ctx, activeSession, name); err != nil || !found || got != updated {
		t.Fatalf("LookupContent = %q, %t, %v", got, found, err)
	}
	if rows, err := store.BySession(ctx, activeSession); err != nil || len(rows) != 1 || rows[0].ID != id || rows[0].Content != "" {
		t.Errorf("BySession = %+v", rows)
	}
}

func checkMissing(t *testing.T, store Store) {
	ctx := t.Context()
	const unknown = "absent"
	if record, ok, err := store.GetRecord(ctx, activeSession, unknown); err != nil || ok || record != (attachments.Artifact{}) {
		t.Errorf("missing GetRecord = %+v, found=%v", record, ok)
	}
	if got, found, err := store.LookupContent(ctx, activeSession, unknown); err != nil || found || got != "" {
		t.Fatalf("missing LookupContent = %q, %t, %v", got, found, err)
	}
	if record, ok, err := store.GetByID(ctx, unknown); err != nil || ok || record != (attachments.Artifact{}) {
		t.Errorf("missing GetByID = %+v, found=%v", record, ok)
	}
	if version, ok, err := store.GetVersion(ctx, unknown, 1); err != nil || ok || version != (attachments.Version{}) {
		t.Errorf("missing GetVersion = %+v, found=%v", version, ok)
	}
	if list, err := store.List(ctx, activeSession); err != nil || list == nil || len(list) != 0 {
		t.Errorf("empty List = %#v", list)
	}
	if list, err := store.BySession(ctx, activeSession); err != nil || list == nil || len(list) != 0 {
		t.Errorf("empty BySession = %#v", list)
	}
	if versions, err := store.ListVersions(ctx, unknown); err != nil || versions == nil || len(versions) != 0 {
		t.Errorf("empty ListVersions = %#v", versions)
	}
	requireMissingFile(t, store, attachments.FileRef{ID: unknown})
	if err := store.Delete(ctx, activeSession, unknown); err != nil {
		t.Errorf("Delete missing name: %v", err)
	}
	if err := store.DeleteByID(ctx, unknown); err == nil {
		t.Error("DeleteByID accepted a missing artifact")
	}

	save(t, store, activeSession, "empty.txt", "text", "")
	if content, ok, err := store.LookupContent(ctx, activeSession, "empty.txt"); err != nil || !ok || content != "" {
		t.Errorf("stored empty content = %q, found=%v", content, ok)
	}
}

func checkOrdinaryNames(t *testing.T, store Store) {
	ctx := t.Context()
	names := []string{"report.page.html", "feedback_index.json", "feedback.old.json"}
	for _, name := range names {
		id := save(t, store, activeSession, name, "text", "contents")
		if row, ok, err := store.GetRecord(ctx, activeSession, name); err != nil || !ok || row.ID != id {
			t.Fatalf("missing %q", name)
		}
		if _, ok, err := store.GetByID(ctx, id); err != nil || !ok {
			t.Fatalf("missing id %q", id)
		}
	}
	rows, err := store.BySession(ctx, activeSession)
	list, listErr := store.List(ctx, activeSession)
	if err != nil || listErr != nil || len(list) != len(names) || len(rows) != len(names) {
		t.Fatal("missing session artifacts")
	}
}

func checkExactFileNames(t *testing.T, store Store) {
	id := save(t, store, activeSession, "report.txt", "text", "original")
	file, err := store.SaveFile(t.Context(), activeSession, " report.txt", strings.NewReader("new"))
	if err != nil || file.ID == id || file.Name != " report.txt" || file.Revision != 1 {
		t.Fatalf("SaveFile aliased a distinct name: %+v, %v", file, err)
	}
	if _, err := store.SaveFile(t.Context(), activeSession, "   ", strings.NewReader("blank")); err == nil {
		t.Fatal("blank filename accepted")
	}
}

func checkFileRevisions(t *testing.T, store Store) {
	ctx := t.Context()
	const (
		name   = "report.pdf"
		first  = "%PDF-1.7\noriginal report\n"
		second = "%PDF-1.7\nupdated report\n"
	)
	importFile := func(content string, revision int) attachments.Artifact {
		t.Helper()
		row, err := store.SaveFile(ctx, activeSession, name, strings.NewReader(content))
		if err != nil || row.ID == "" || row.Content != "" || row.Revision != revision ||
			attachments.ArtifactKind(row.Kind) != attachments.ArtifactKindPDF || row.MimeType != "application/pdf" || row.SizeBytes != len(content) {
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
	if versions, err := store.ListVersions(ctx, initial.ID); err != nil || len(versions) != 1 || versions[0].Revision != 1 {
		t.Fatalf("file archive = %+v", versions)
	}

	for _, failure := range []struct {
		name   string
		reader io.Reader
	}{
		{"oversize", strings.NewReader(strings.Repeat("x", int(fileLimit)+1))},
		{"read error", io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(io.ErrUnexpectedEOF))},
	} {
		if _, err := store.SaveFile(ctx, activeSession, name, failure.reader); err == nil {
			t.Errorf("%s upload succeeded", failure.name)
		}
	}
	if versions, err := store.ListVersions(ctx, initial.ID); err != nil || len(versions) != 1 || versions[0].Revision != 1 {
		t.Fatalf("failed imports changed the archive: %+v", versions)
	}
	checkFile(t, store, attachments.FileRef{ID: initial.ID, Revision: 1}, 1, first)
	checkFile(t, store, attachments.FileRef{ID: initial.ID}, 2, second)
	requireMissingFile(t, store, attachments.FileRef{ID: initial.ID, Revision: 3})
}

func checkFile(t *testing.T, store Store, ref attachments.FileRef, revision int, content string) {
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

func requireMissingFile(t *testing.T, store Store, ref attachments.FileRef) {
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
		originalContent = "unchanged"
		textKind        = string(attachments.ArtifactKindText)
	)
	id := save(t, store, activeSession, name, textKind, originalContent)
	if _, err := store.Save(ctx, activeSession, name, "image", "not-base64%%%"); err == nil {
		t.Error("Save accepted invalid image bytes")
	}
	row, ok, err := store.GetByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || row.Revision != 1 || attachments.ArtifactKind(row.Kind) != attachments.ArtifactKindText || row.Content != originalContent {
		t.Fatalf("failed save changed the live row: %+v, found=%v", row, ok)
	}
	if archived, err := store.ListVersions(ctx, id); err != nil || len(archived) != 0 {
		t.Errorf("failed save archived a revision: %+v", archived)
	}
	if got := save(t, store, activeSession, name, "text", "replacement"); got != id {
		t.Errorf("valid retry changed ID from %q to %q", id, got)
	}
	if row, ok, err := store.GetByID(ctx, id); err != nil || !ok || row.Revision != 2 {
		t.Errorf("valid retry revision = %+v, found=%v", row, ok)
	}
}

func checkDeletion(t *testing.T, store Store) {
	ctx := t.Context()
	const name = "result.txt"
	save(t, store, activeSession, name, "text", "active original")
	active := save(t, store, activeSession, name, "text", "active updated")
	save(t, store, closedSession, name, "text", "terminal original")
	terminal := save(t, store, closedSession, name, "text", "terminal updated")
	if active == terminal {
		t.Fatal("same-name artifacts in different sessions share an ID")
	}
	if err := store.DeleteByID(ctx, terminal); err != nil {
		t.Fatalf("DeleteByID terminal artifact: %v", err)
	}
	requireDeleted(t, store, terminal)
	if versions, err := store.ListVersions(ctx, active); err != nil || len(versions) != 1 || versions[0].Revision != 1 {
		t.Errorf("deleting another session changed active revisions: %+v", versions)
	}
	if err := store.Delete(ctx, activeSession, name); err != nil {
		t.Fatalf("Delete by session and name: %v", err)
	}
	requireDeleted(t, store, active)
	if err := store.Delete(ctx, activeSession, name); err != nil {
		t.Errorf("repeated Delete by session and name: %v", err)
	}
	orphan := save(t, store, "missing-session", name, "text", "orphaned")
	if err := store.DeleteByID(ctx, orphan); err != nil {
		t.Fatalf("DeleteByID orphan artifact: %v", err)
	}
	requireDeleted(t, store, orphan)
}

func requireDeleted(t *testing.T, store Store, id string) {
	t.Helper()
	if row, ok, err := store.GetByID(t.Context(), id); err != nil || ok {
		t.Errorf("deleted live artifact remains: %+v", row)
	}
	if rows, err := store.ListVersions(t.Context(), id); err != nil || len(rows) != 0 {
		t.Errorf("deleted revisions remain: %+v", rows)
	}
}
