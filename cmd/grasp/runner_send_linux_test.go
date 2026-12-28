package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/plugintest"
	opsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

type uploadCounter struct {
	io.ReadCloser
	transferred *atomic.Int64
}

func (r uploadCounter) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	r.transferred.Add(int64(n))
	return n, err
}

// The first request stops between the two commits. The second commits the
// attachment. Neither response reaches stdio. Eight retries then race.
func TestIsolatedRunnerSendArtifact(t *testing.T) {
	plugintest.Requires(t, "artifact")
	var attempts, transferred atomic.Int64
	testRunner(t, "send_artifact", func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Grasp-Artifact") == "" {
				next.ServeHTTP(w, r)
				return
			}
			meta, _ := base64.RawURLEncoding.DecodeString(r.Header.Get("X-Grasp-Artifact"))
			if bytes.Contains(meta, []byte(`"path"`)) || !bytes.Contains(meta, []byte(`"name":"send_artifact"`)) {
				t.Error("invalid Runner envelope")
			}
			r.Body = uploadCounter{r.Body, &transferred}
			if n := attempts.Add(1); n <= 2 {
				rec := httptest.NewRecorder()
				next.ServeHTTP(rec, r)
				if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":false`)) != (n == 2) {
					t.Errorf("unexpected outcome before dropped reply %d: %d %s", n, rec.Code, rec.Body)
				}
				panic(http.ErrAbortHandler)
			}
			next.ServeHTTP(w, r)
		})
	}, checkRunnerDelivery)
	if attempts.Load() != 10 || transferred.Load() != 5 {
		t.Fatalf("path calls=%d, transferred=%d", attempts.Load(), transferred.Load())
	}
	t.Log("10 path attempts, 5 bytes transferred, one delivery, ID replay after local deletion")
}

func checkRunnerDelivery(t *testing.T, root string, core *installationServices, p *projectServices) {
	id := createPlatformChats(t, core, p, "files")[0]
	db := core.Storage.DB
	var chat conversationschema.Conversation
	if err := db.Take(&chat, "id = ?", id).Error; err != nil || !filepath.IsLocal(chat.WorkDir) {
		t.Fatal("missing workspace", err)
	}
	dir := filepath.Join(root, "workspace", chat.WorkDir)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "report.md"), []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	// This test must compile even when the artifact plugin is removed.
	const deliveryTable = "artifact_deliveries"
	var rejected atomic.Bool
	if err := db.Callback().Create().Before("gorm:create").Register("test:reject_first_delivery", func(tx *gorm.DB) {
		if tx.Statement.Table == deliveryTable && !rejected.Swap(true) {
			_ = tx.AddError(errors.New("interrupted after registration"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.sessions.QueueTurn(id, "alice", opsapi.TurnInput{ClientMessageID: "send-" + id, Text: "send file"}); err != nil {
		t.Fatal(err)
	}
	sandboxtest.WaitForWithin(t, "stdio file delivery", 50*time.Second, func() bool {
		rows, err := p.sessions.Messages(id, "alice")
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) < 2 {
			return false
		}
		if rows[1].Error != "" {
			t.Fatal(rows[1].Error)
		}
		return rows[1].Content == "delivery verified"
	})
	sandboxtest.WaitFor(t, "Worker settled", func() bool { return p.sessions.ActiveCount() == 0 })
	waitRunnerSettled(t, id)
	for _, table := range []string{"artifact_registrations", deliveryTable} {
		var count int64
		if err := db.Table(table).Where("session_id = ?", id).Count(&count).Error; err != nil || count != 1 {
			t.Fatalf("%s rows: %d %v", table, count, err)
		}
	}
	store := core.Http.Handlers.SessionArtifacts.(attachments.Service)
	latest, err := store.SaveFile(t.Context(), id, "report.md", strings.NewReader("second"))
	if err != nil || latest.Revision != 2 {
		t.Fatalf("updated: %+v %v", latest, err)
	}
	rows, err := p.sessions.Messages(id, "alice")
	if err != nil || len(rows) != 2 || len(rows[1].Files) != 1 {
		t.Fatalf("history missing attachment: %v", err)
	}
	got := rows[1].Files[0]
	if got.ArtifactID != latest.ID || got.Revision != 1 || got.Caption != "original" {
		t.Fatalf("history: %+v", got)
	}
	checkRegisteredRevision(t, store, got.ArtifactID, got.Name, got.Revision, []byte("first"))
}
