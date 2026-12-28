package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/plugintest"
	opsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

// Exercise the packaged stdio client and real Runner listener. All three
// chats see the same artifact ID. Only its owner may get a path.
func TestIsolatedRunnerGetArtifact(t *testing.T) {
	plugintest.Requires(t, "artifact")
	var streams atomic.Int32
	testRunner(t, "get_artifact", func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Accept") == "application/octet-stream" {
				streams.Add(1)
			}
			next.ServeHTTP(w, r)
		})
	}, checkRetrievedFiles)
	if streams.Load() != 1 {
		t.Fatalf("got %d file requests, want one", streams.Load())
	}
}

func checkRetrievedFiles(t *testing.T, root string, core *installationServices, p *projectServices) {
	ids := createPlatformChats(t, core, p, "owner", "other", "third")
	store := core.Http.Handlers.SessionArtifacts.(attachments.Service)
	var item attachments.Artifact
	for _, data := range []string{"initial", "fixed\x00bytes", "latest"} {
		var err error
		item, err = store.SaveFile(t.Context(), ids[0], "report.bin", strings.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
	}
	if item.Revision != 3 {
		t.Fatal("expected a newer live revision")
	}
	for i, id := range ids {
		var row conversationschema.Conversation
		if err := core.Storage.DB.Where("id = ?", id).Take(&row).Error; err != nil || !filepath.IsLocal(row.WorkDir) {
			t.Fatal("missing workspace", err)
		}
		if err := os.MkdirAll(filepath.Join(root, "workspace", row.WorkDir), 0700); err != nil {
			t.Fatal(err)
		}
		role := "denied"
		if i == 0 {
			role = "owner"
		}
		if err := os.WriteFile(filepath.Join(root, "exchange", row.ChatID), []byte(role+" "+item.ID), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := p.sessions.QueueTurn(id, "alice", opsapi.TurnInput{ClientMessageID: "get-" + id, Text: "retrieve version"}); err != nil {
			t.Fatal(err)
		}
		sandboxtest.WaitForWithin(t, "stdio artifact retrieval", 50*time.Second, func() bool {
			rows, err := p.sessions.Messages(id, "alice")
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) < 2 {
				return false
			}
			if rows[1].Error != "" || len(rows[1].Files) != 0 || len(rows) != 2 {
				t.Fatalf("unexpected retrieval response: %s", rows[1].Error)
			}
			return rows[1].Content == "retrieval verified"
		})
	}
	sandboxtest.WaitFor(t, "Workers settled", func() bool { return p.sessions.ActiveCount() == 0 })
	waitRunnerSettled(t, ids...)
}
