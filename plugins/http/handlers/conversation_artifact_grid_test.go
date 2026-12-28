package handlers_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
)

func newGridFixture(t *testing.T) (*conversationResourcesFixture, string, string) {
	t.Helper()
	f := newConversationResourcesFixture(t)
	sender := f.session
	sender.ID, sender.ChatID = "producer", "producer-chat"
	if err := f.db.Create(&sender).Error; err != nil {
		t.Fatal(err)
	}
	save := func(session, marker string) string {
		body := fmt.Sprintf("<!doctype html><html><head><title>%s</title></head><body><h1>%s</h1><p>page.html</p></body></html>", marker, marker)
		a, err := f.artifacts.SaveFile(t.Context(), session, "page.html", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		return a.ID
	}
	own := save(f.session.ID, "B-V1")
	var id string
	for _, marker := range []string{"A-V1", "A-V2", "A-V3"} {
		id = save(sender.ID, marker)
	}
	for _, rev := range []int{1, 1, 2} {
		path := fmt.Sprintf("/api/conversations/producer/artifacts/%s/versions/%d/shares/current", id, rev)
		if w := f.do(http.MethodPut, path, nil); w.Code != http.StatusNoContent {
			t.Fatalf("grant v%d: %d %s", rev, w.Code, w.Body)
		}
	}
	f.host.SetActiveSession(f.session.ID, &grants.AgentCapabilities{Tools: []string{grants.ToolPinArtifact, grants.ToolSetPreview, "list_artifacts", "get_artifact", "read_reference"}})
	return f, own, id
}

func (f *conversationResourcesFixture) gridCatalog(t *testing.T) []attachments.Info {
	t.Helper()
	raw := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_artifacts","arguments":{}}}`)
	status, body := f.host.ServeRPC(f.session.ID, "fixture-"+f.session.ChatID, raw)
	var out struct {
		Result struct {
			IsError bool
			Content []struct{ Text string }
		}
	}
	var list struct{ Items []attachments.Info }
	if status != 200 || json.Unmarshal(body, &out) != nil || out.Result.IsError || len(out.Result.Content) != 1 || json.Unmarshal([]byte(out.Result.Content[0].Text), &list) != nil {
		t.Fatalf("MCP listing: %d %s", status, body)
	}
	return list.Items
}

func TestConversationReadableGrid(t *testing.T) {
	plugintest.Requires(t, "artifact")
	f, own, id := newGridFixture(t)
	const appURL = "https://app.example.com/preserved"
	f.registerApp(t, appURL)
	if !f.pin(t, own, 1) || f.pin(t, id, 1) {
		t.Fatal("pin did not respect ownership")
	}
	f.host.SetActiveSession(f.session.ID, &grants.AgentCapabilities{Tools: []string{"list_artifacts"}})
	assertGrid := func(count int) {
		t.Helper()
		rec := f.do(http.MethodGet, "/api/conversations/current/resources", nil)
		var view struct {
			Artifacts       []attachments.Artifact
			PreviewArtifact attachments.FileRef
			Preview         struct{ URL string }
		}
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &view) != nil || len(view.Artifacts) != count || view.Preview.URL != appURL || view.PreviewArtifact.ID != own || view.PreviewArtifact.Revision != 1 {
			t.Fatalf("resources: %s", rec.Body)
		}
		got := make([]attachments.Info, len(view.Artifacts))
		for i, a := range view.Artifacts {
			got[i] = a.Info()
			if a.Name != "page.html" || (a.ID == own && (!a.Local || a.Revision != 1)) || (a.ID == id && (!a.Shared || a.Revision >= count)) {
				t.Fatalf("unexpected row %+v", a)
			}
		}
		if list := f.gridCatalog(t); !slices.Equal(got, list) {
			t.Fatalf("grid %+v, tool %+v", got, list)
		}
	}
	check := func(method, path string, status int, marker string) {
		t.Helper()
		w := f.do(method, "/api/"+path, nil)
		if w.Code != status || !strings.Contains(w.Body.String(), marker) {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
	}
	base := "conversations/current/artifacts/" + id + "/versions"
	assertGrid(3)
	check("GET", base, 404, "")
	check("GET", "conversations/current/artifacts/"+own+"/versions", 200, "")
	check("GET", base+"/1/download", 200, "A-V1")
	check("GET", base+"/2/download", 200, "A-V2")
	check("HEAD", base+"/2/download", 200, "")
	check("GET", base+"/3/download", 404, "")
	check("GET", "conversations/current/artifacts?limit=0", 400, "")
	check("GET", "conversations/current/artifacts?cursor=invalid", 400, "")
	check("DELETE", "conversations/producer/artifacts/"+id+"/versions/2/shares/current", 204, "")
	assertGrid(2)
	check("GET", base+"/1/download", 200, "A-V1")
	check("GET", base+"/2/download", 404, "")
	check("HEAD", base+"/2/download", 404, "")
	check("GET", "artifacts/"+id+"/content", 200, "A-V3")
	check("GET", "artifacts/"+id+"/versions/2/content", 200, "A-V2")
}
