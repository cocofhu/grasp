package main

import (
	"encoding/json"
	"fmt"
	"io"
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

// Use a saved handle and the recipient's live turn after the source changed.
// The handle grants only the selected version, independently of the catalog.
func checkPinnedRetrieval(t *testing.T, n *nodeProcess, turn runnerStart, path, ref string, file attachments.Artifact) {
	t.Helper()
	rpc := func(args string) string {
		return fmt.Sprintf(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"get_artifact","arguments":%s}}`, args)
	}
	for _, args := range []string{
		fmt.Sprintf(`{"ref":%q,"revision":2}`, ref),
		fmt.Sprintf(`{"artifact_id":%q,"revision":2}`, file.ID),
		`{"ref":"missing"}`,
	} {
		body := n.request(t, "POST", path, turn.token, rpc(args), 200)
		if !strings.Contains(body, `"isError":true`) || strings.Contains(body, file.SHA256) {
			t.Fatal("accepted an unauthorized revision")
		}
	}
	body := rpc(fmt.Sprintf(`{"ref":%q}`, ref))
	var reply struct {
		Result struct {
			Content []struct{ Text string }
			IsError bool
		}
	}
	var meta struct {
		ArtifactID, SHA256  string
		Revision, SizeBytes int
	}
	if json.Unmarshal([]byte(n.request(t, "POST", path, turn.token, body, 200)), &reply) != nil ||
		reply.Result.IsError || len(reply.Result.Content) != 1 || json.Unmarshal([]byte(reply.Result.Content[0].Text), &meta) != nil ||
		meta.ArtifactID != file.ID || meta.Revision != 1 || meta.SizeBytes != file.SizeBytes || meta.SHA256 != file.SHA256 {
		t.Fatal("wrong attached metadata")
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, turn.endpoint, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+turn.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/octet-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK || string(data) != "pinned" || resp.Trailer.Get("X-Grasp-Complete") != "1" {
		t.Fatal("wrong attached stream")
	}
}
