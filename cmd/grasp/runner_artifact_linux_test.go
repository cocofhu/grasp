package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/plugintest"
	opsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

// Faults are injected on the dedicated Runner listener, after the real
// Worker has resolved its own file and stripped the path.
func TestIsolatedRunnerRegistration(t *testing.T) {
	plugintest.Requires(t, "artifact")
	var dropped, interrupted atomic.Bool
	testRunner(t, "register_artifact", func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			meta, _ := base64.RawURLEncoding.DecodeString(r.Header.Get("X-Grasp-Artifact"))
			if bytes.Contains(meta, []byte(`"path"`)) {
				t.Error("local path left Runner")
			}
			if bytes.Contains(meta, []byte(`"operation_id":"interrupted"`)) {
				interrupted.Store(true)
				r.Body = io.NopCloser(io.LimitReader(r.Body, 2))
			}
			if bytes.Contains(meta, []byte(`"operation_id":"lost"`)) && !dropped.Swap(true) {
				recorder := httptest.NewRecorder()
				next.ServeHTTP(recorder, r)
				if recorder.Code != 200 || !bytes.Contains(recorder.Body.Bytes(), []byte(`"isError":false`)) {
					t.Error("first request did not commit")
				}
				panic(http.ErrAbortHandler)
			}
			next.ServeHTTP(w, r)
		})
	}, checkRegisteredFiles)
	if !dropped.Load() || !interrupted.Load() {
		t.Error("missing fault injection")
	}
}

func checkRegisteredFiles(t *testing.T, root string, core *installationServices, p *projectServices) {
	id := createPlatformChats(t, core, p, "files")[0]
	var row conversationschema.Conversation
	if err := core.Storage.DB.Where("id = ?", id).Take(&row).Error; err != nil || !filepath.IsLocal(row.WorkDir) {
		t.Fatal("missing workspace", err)
	}
	dir := filepath.Join(root, "workspace", row.WorkDir)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "report.txt"), []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/hosts", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	large, err := os.Create(filepath.Join(dir, "oversize"))
	if err != nil {
		t.Fatal(err)
	}
	if err := large.Truncate(core.Storage.MaxFileBytes + 1); err != nil {
		t.Fatal(err)
	}
	if err := large.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := p.sessions.QueueTurn(id, "alice", opsapi.TurnInput{ClientMessageID: "files-" + id, Text: "register files"}); err != nil {
		t.Fatal(err)
	}
	sandboxtest.WaitForWithin(t, "stdio file registration", 50*time.Second, func() bool {
		rows, err := p.sessions.Messages(id, "alice")
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) < 2 {
			return false
		}
		if rows[1].Error != "" || len(rows[1].Files) != 0 || len(rows) != 2 {
			t.Fatalf("unexpected delivery or failure: %s", rows[1].Error)
		}
		return rows[1].Content == "artifacts verified"
	})
	sandboxtest.WaitFor(t, "Worker settled", func() bool { return p.sessions.ActiveCount() == 0 })
	waitRunnerSettled(t, id)
	store := core.Http.Handlers.SessionArtifacts.(attachments.Service)
	list, err := store.BySession(t.Context(), id)
	if err != nil || len(list) != 6 {
		t.Fatalf("unexpected visible versions: %v %v", list, err)
	}
	kinds := map[string]string{"parallel.txt": "text", "report.txt": "text", "page.html": "html", "guide.md": "markdown", "shot.png": "image", "files.zip": "file"}
	for _, entry := range list {
		checkRegisteredFile(t, store, dir, id, entry, kinds[entry.Name])
	}
}

func checkRegisteredFile(t *testing.T, store attachments.Service, dir, sessionID string, entry attachments.Artifact, kind string) {
	t.Helper()
	if entry.Kind != kind || entry.SessionID != sessionID {
		t.Fatalf("unexpected file: %+v", entry)
	}
	local := entry.Name
	if local == "parallel.txt" {
		local = "report.txt"
	}
	want, err := os.ReadFile(filepath.Join(dir, local))
	if err != nil {
		t.Fatal(err)
	}
	versions := [][]byte{want}
	if entry.Name == "report.txt" {
		versions = [][]byte{[]byte("first"), []byte("second"), []byte("first")}
	}
	if entry.Revision != len(versions) {
		t.Fatal("unexpected revision", entry.Revision)
	}
	for idx, body := range versions {
		checkRegisteredRevision(t, store, entry.ID, entry.Name, idx+1, body)
	}
}

func checkRegisteredRevision(t *testing.T, store attachments.Service, id, name string, revision int, body []byte) {
	t.Helper()
	file, err := store.OpenFile(t.Context(), attachments.FileRef{ID: id, Revision: revision})
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(file.Reader)
	_ = file.Reader.Close()
	if err != nil || !bytes.Equal(body, got) || file.SHA256 != fmt.Sprintf("%x", sha256.Sum256(body)) || file.Artifact.SizeBytes != len(body) {
		t.Fatalf("wrong %s v%d", name, revision)
	}
	t.Logf("verified %s v%d, %d bytes, sha256 %s", name, revision, len(body), file.SHA256)
}
