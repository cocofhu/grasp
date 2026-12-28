package main

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/plugintest"
	opsapi "github.com/cocofhu/grasp/plugins/agent-loop/execution/api"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/chatref"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
)

// All three Chats use the same packaged Runner. Repeat the withdrawal
// with an independent, user-attached reference to the same revision.
func TestIsolatedRunnerGetArtifact(t *testing.T) {
	plugintest.Requires(t, "artifact")
	for _, attached := range []bool{false, true} {
		t.Run(fmt.Sprintf("attached-%t", attached), func(t *testing.T) {
			if attached {
				plugintest.Requires(t, "reference/artifact")
			}
			probe := &artifactProbe{attached: attached, accepted: make(chan string, 1), resume: make(chan struct{}, 1)}
			defer close(probe.resume)
			testRunner(t, "get_artifact", probe.intercept, probe.checkRetrievedFiles)
			if probe.streams.Load() != 1 {
				t.Fatalf("got %d file requests, want one", probe.streams.Load())
			}
		})
	}
}

type artifactProbe struct {
	attached bool
	streams  atomic.Int32
	hold     atomic.Bool
	accepted chan string
	resume   chan struct{}
}

// Hold one successful metadata response after platform authorization.
// The Runner must not trust that response alone when returning a cached path.
func (probe *artifactProbe) intercept(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") == "application/octet-stream" {
			probe.streams.Add(1)
		}
		if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/mcp/sessions/") || !probe.hold.CompareAndSwap(true, false) {
			next.ServeHTTP(w, r)
			return
		}
		rec := httptest.NewRecorder()
		next.ServeHTTP(rec, r)
		probe.accepted <- rec.Body.String()
		select {
		case <-r.Context().Done():
			return
		case <-probe.resume:
		}
		maps.Copy(w.Header(), rec.Header())
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
	})
}

func (probe *artifactProbe) checkRetrievedFiles(t *testing.T, root string, core *installationServices, p *projectServices) {
	ids := retrievalChats(t, core, p)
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
		role := []string{"owner", "recipient", "denied"}[i]
		if err := os.WriteFile(filepath.Join(root, "exchange", row.ChatID), []byte(role+" "+item.ID), 0600); err != nil {
			t.Fatal(err)
		}
		input := opsapi.TurnInput{ClientMessageID: "get-" + id, Text: "retrieve version"}
		version := attachments.FileRef{ID: item.ID, Revision: 2}
		if role == "recipient" && probe.attached {
			input.References = []chatref.ReferenceInput{{Kind: string(chatref.ReferenceKindArtifact), Target: version.ID, Revision: version.Revision}}
		}
		if _, err := p.sessions.QueueTurn(id, "alice", input); err != nil {
			t.Fatal(err)
		}
		if role == "recipient" {
			probe.changeGrant(t, filepath.Join(root, "exchange"), store, p, ids[0], id, version)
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

func (probe *artifactProbe) changeGrant(t *testing.T, dir string, store attachments.Service, p *projectServices, owner, target string, version attachments.FileRef) {
	t.Helper()
	wait := func(name string) {
		sandboxtest.WaitForWithin(t, "recipient "+name, 50*time.Second, func() bool {
			_, err := os.Stat(filepath.Join(dir, name))
			return err == nil
		})
	}
	wait("denied")
	handle := "-"
	if probe.attached {
		rows, err := p.sessions.Messages(target, "alice")
		if err != nil || len(rows) == 0 || len(rows[0].References) != 1 || rows[0].References[0].Anchor != "2" {
			t.Fatalf("missing pinned v2 reference: %v", err)
		}
		handle = rows[0].References[0].ID
	}
	if err := store.SetShare(t.Context(), "alice", owner, target, version, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "handle"), []byte(handle), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "shared"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	wait("warm")
	probe.hold.Store(true)
	if err := os.WriteFile(filepath.Join(dir, "next"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case meta := <-probe.accepted:
		if !strings.Contains(meta, version.ID) || !strings.Contains(meta, "sha256") || !strings.Contains(meta, `"isError":false`) {
			t.Fatal("expected an authorized version before revocation")
		}
	case <-time.After(30 * time.Second):
		t.Fatal("missing metadata request")
	}
	if err := store.SetShare(t.Context(), "alice", owner, target, version, true); err != nil {
		t.Fatal(err)
	}
	probe.resume <- struct{}{}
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

func retrievalChats(t *testing.T, core *installationServices, p *projectServices) []string {
	t.Helper()
	ids := createPlatformChats(t, core, p, "owner", "other", "third")
	// A shared sandbox can host distinct checkouts. Only explicit grants
	// cross them, even when a file is already in the Runner cache.
	for i, id := range ids[1:] {
		if err := core.Storage.DB.Model(&conversationschema.Conversation{}).Where("id = ?", id).Update("space_id", fmt.Sprintf("retrieval-%d", i)).Error; err != nil {
			t.Fatal(err)
		}
	}
	return ids
}
