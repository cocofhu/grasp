package main

import (
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/plugintest"
	opsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/agent/credentials/credentialtest"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

func runnerAddress(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln
}

func TestRunnerListenerLifecycle(t *testing.T) {
	credentialtest.SetKey(t)
	for _, conflict := range []bool{true, false} {
		ln := runnerAddress(t)
		root := t.TempDir()
		cfg := runnerConfig(t, root, ln.Addr().String())
		if !conflict {
			_ = ln.Close()
		}
		node, cancel, done := serveConfiguredTestNode(t, sandboxtest.New(t).Client(), root, cfg)
		if conflict {
			select {
			case err := <-done:
				if err == nil || !strings.Contains(err.Error(), "server.mcp_listen") || node.app.Load() != nil {
					t.Fatalf("unexpected startup with occupied Runner listener: %v", err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("occupied Runner listener did not stop startup")
			}
			continue
		}
		sandboxtest.WaitFor(t, "published node", func() bool { return node.app.Load() != nil })
		n := &nodeProcess{url: cfg.Server.MCPAdvertise}
		n.request(t, "POST", "/mcp/sessions/id", "", "", 401)
		n.request(t, "GET", "/api/live", "", "", 404)
		cancel(nil)
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("node failed to drain")
		}
		rebound, err := net.Listen("tcp", cfg.Server.MCPListen)
		if err != nil {
			t.Fatal(err)
		}
		_ = rebound.Close()
	}
}

func runnerTurnFixture(t *testing.T) (*installationServices, *projectServices, *nodeProcess, <-chan runnerStart) {
	t.Helper()
	credentialtest.SetKey(t)
	ln := runnerAddress(t)
	cfg := runnerConfig(t, t.TempDir(), ln.Addr().String())
	core := openPreviewInstallation(t, cfg)
	url, starts, _ := platformGuest(t)
	project := openRunnerProject(t, core, sandboxtest.Client(url, ""))
	srv := core.serveRunner(ln, func(err error) { t.Errorf("listener stopped: %v", err) })
	t.Cleanup(func() { _ = srv.Close() })
	n := &nodeProcess{url: cfg.Server.MCPAdvertise}
	return core, project, n, starts
}

// The guest records private dispatch headers so we can submit a genuine
// bearer to a sibling's URL, something the stdio protocol cannot request.
func TestRunnerTurnIsolation(t *testing.T) {
	core, project, n, starts := runnerTurnFixture(t)
	ids := seedPlatformChats(t, core, project, []string{"get_history"}, "one", "two")
	var turns []runnerStart
	for _, id := range ids {
		receipt, err := project.sessions.QueueTurn(id, "alice", opsapi.TurnInput{ClientMessageID: id, Text: "read"})
		if err != nil {
			t.Fatal(err)
		}
		item := awaitRunnerStart(t, starts, receipt.UserMsgID)
		if item.endpoint != n.url+"/mcp/sessions/"+id {
			t.Fatal("wrong Runner endpoint")
		}
		turns = append(turns, item)
	}
	for i, item := range turns {
		checkHistory(t, n, ids[i], item, true)
		checkHistory(t, n, ids[1-i], item, false)
		if plugintest.Selected("reference/artifact") {
			n.request(t, "GET", "/mcp/sessions/"+ids[i]+"/references/unknown", item.token, "", 401)
		}
	}
	for _, item := range turns {
		close(item.complete)
	}
	sandboxtest.WaitFor(t, "both turns completed", func() bool { return project.sessions.ActiveCount() == 0 })
	waitRunnerSettled(t, ids...)
	for i, item := range turns {
		checkHistory(t, n, ids[i], item, false)
	}
}

func TestRunnerPinnedReference(t *testing.T) {
	plugintest.Requires(t, "reference/artifact")
	core, project, n, starts := runnerTurnFixture(t)
	ids := seedPlatformChats(t, core, project, []string{"read_reference", "list_artifacts", "get_artifact"}, "source", "destination")
	// A reference grant is relevant only outside the shared checkout.
	if err := core.Storage.DB.Model(&conversationschema.Conversation{}).Where("id = ?", ids[0]).Update("space_id", "reference-source").Error; err != nil {
		t.Fatal(err)
	}
	store := core.Http.Handlers.SessionArtifacts.(attachments.Service)
	file, err := store.SaveFile(t.Context(), ids[0], "note.txt", strings.NewReader("pinned"))
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := project.sessions.QueueTurn(ids[1], "alice", opsapi.TurnInput{
		ClientMessageID: "read", Text: "read attached",
		References: []chatref.ReferenceInput{{Kind: string(chatref.ReferenceKindArtifact), Target: file.ID}},
	})
	if err != nil {
		t.Fatal(err)
	}
	item := awaitRunnerStart(t, starts, receipt.UserMsgID)
	defer func() {
		close(item.complete)
		sandboxtest.WaitFor(t, "reference turn completed", func() bool { return project.sessions.ActiveCount() == 0 })
		waitRunnerSettled(t, ids[1])
	}()
	rows, err := project.sessions.Messages(ids[1], "alice")
	if err != nil || len(rows) == 0 || len(rows[0].References) != 1 || rows[0].References[0].Anchor != "1" {
		t.Fatalf("expected a pinned revision: %v", err)
	}
	latest, err := store.SaveFile(t.Context(), ids[0], "note.txt", strings.NewReader("latest"))
	if err != nil || latest.ID != file.ID || latest.Revision != 2 {
		t.Fatalf("second revision: %v", err)
	}
	path := "/mcp/sessions/" + ids[1]
	ref := path + "/references/" + rows[0].References[0].ID
	n.request(t, "GET", ref, "", "", 401)
	n.request(t, "GET", strings.Replace(ref, ids[1], ids[0], 1), item.token, "", 401)
	n.request(t, "GET", ref+"?revision=2", item.token, "", 400)
	n.request(t, "GET", path+"/references/missing", item.token, "", 404)
	if n.request(t, "GET", ref, item.token, "", 200) != "pinned" {
		t.Fatal("download did not use the attached revision")
	}
	checkPinnedRetrieval(t, n, item, path, rows[0].References[0].ID, file)
	checkReferenceOnly := func() {
		t.Helper()
		items := runnerArtifactCatalog(t, n, path, item.token)
		if len(items) != 1 || items[0].Name != file.Name || items[0].ID != file.ID || items[0].Revision != 1 ||
			items[0].Shared || !items[0].Referenced || items[0].Ref != rows[0].References[0].ID {
			t.Fatalf("expected only the original reference, got %+v", items)
		}
	}
	checkReferenceOnly()
	// Granting and withdrawing direct access must preserve the saved reference.
	pin := attachments.FileRef{ID: file.ID, Revision: 1}
	if err := store.SetShare(t.Context(), "alice", ids[0], ids[1], pin, false); err != nil {
		t.Fatal(err)
	}
	shared := runnerArtifactCatalog(t, n, path, item.token)
	if len(shared) != 1 || shared[0].ID != file.ID || shared[0].Revision != 1 || !shared[0].Shared || !shared[0].Referenced {
		t.Fatalf("expected one shared, pinned revision, got %+v", shared)
	}
	if err := store.SetShare(t.Context(), "alice", ids[0], ids[1], pin, true); err != nil {
		t.Fatal(err)
	}
	checkReferenceOnly()
	if n.request(t, "GET", ref, item.token, "", 200) != "pinned" {
		t.Fatal("withdrawal must preserve the pinned reference")
	}
	checkPinnedRetrieval(t, n, item, path, rows[0].References[0].ID, file)
	noShare := fmt.Sprintf(`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"get_artifact","arguments":{"artifact_id":%q,"revision":1}}}`, file.ID)
	if out := n.request(t, "POST", path, item.token, noShare, 200); !strings.Contains(out, `"isError":true`) || strings.Contains(out, file.SHA256) {
		t.Fatal("direct access survived without a share")
	}
}

func runnerArtifactCatalog(t *testing.T, n *nodeProcess, path, token string) []attachments.Info {
	t.Helper()
	raw := n.request(t, "POST", path, token, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"list_artifacts","arguments":{}}}`, 200)
	var response struct {
		Result struct {
			IsError bool
			Content []struct{ Text string }
		}
	}
	if err := json.Unmarshal([]byte(raw), &response); err != nil || response.Result.IsError || len(response.Result.Content) != 1 {
		t.Fatal("missing Runner artifact list")
	}
	var page struct{ Items []attachments.Info }
	if err := json.Unmarshal([]byte(response.Result.Content[0].Text), &page); err != nil || page.Items == nil {
		t.Fatal("expected a page of artifact revisions")
	}
	return page.Items
}
