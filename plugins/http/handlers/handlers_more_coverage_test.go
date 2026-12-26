package handlers_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/plugintest"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
)

func TestRenameAgentBranches(t *testing.T) {
	hn := newHarness(t)
	seedAgent(t, hn, "OldName")
	w := hn.do(http.MethodPost, "/api/agents/OldName/rename", map[string]any{"name": "NewName"})
	if w.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", w.Code, w.Body.String())
	}
	w = hn.do(http.MethodPost, "/api/agents/Missing/rename", map[string]any{"name": "X"})
	if w.Code != http.StatusNotFound {
		t.Fatalf("rename missing: %d", w.Code)
	}
	seedAgent(t, hn, "Other")
	w = hn.do(http.MethodPost, "/api/agents/NewName/rename", map[string]any{"name": "Other"})
	if w.Code != http.StatusConflict {
		t.Fatalf("rename conflict: %d", w.Code)
	}
	w = hn.do(http.MethodPost, "/api/agents/NewName/rename", map[string]any{"name": ""})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("rename empty: %d", w.Code)
	}
}

func TestDeleteAgent(t *testing.T) {
	hn := newHarness(t)
	enableAdmin(t, hn.db)
	seedAgent(t, hn, "DelAgent")
	w := hn.do(http.MethodDelete, "/api/agents/DelAgent", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("delete agent: %d %s", w.Code, w.Body.String())
	}
}

func TestArtifactContentReturnsETag(t *testing.T) {
	plugintest.Requires(t, "artifact")
	hn := newHarness(t)
	seedArtifactOwner(t, hn.db, "chat-et")
	content := `{"summary":"x"}`
	if _, err := hn.artifacts.Save(context.Background(), "chat-et", "report.md", "json", content); err != nil {
		t.Fatal(err)
	}
	var art artifactschema.Artifact
	if err := hn.db.Where("session_id = ? AND name = ?", "chat-et", "report.md").First(&art).Error; err != nil {
		t.Fatal(err)
	}
	w := hn.do(http.MethodGet, "/api/artifacts/"+art.ID+"/content", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("content: %d %s", w.Code, w.Body.String())
	}
	if w.Header().Get("ETag") == "" {
		t.Fatal("missing ETag header")
	}
	if !strings.Contains(w.Body.String(), `"revision":1`) {
		t.Fatalf("artifact content should include revision, got %s", w.Body.String())
	}
}

func TestArtifactVersionListAndContent(t *testing.T) {
	plugintest.Requires(t, "artifact")
	hn := newHarness(t)
	seedArtifactOwner(t, hn.db, "chat-ver")
	if _, err := hn.artifacts.Save(context.Background(), "chat-ver", "report.md", "json", `{"v":1}`); err != nil {
		t.Fatal(err)
	}
	if _, err := hn.artifacts.Save(context.Background(), "chat-ver", "report.md", "json", `{"v":2}`); err != nil {
		t.Fatal(err)
	}
	var art artifactschema.Artifact
	if err := hn.db.Where("session_id = ? AND name = ?", "chat-ver", "report.md").First(&art).Error; err != nil {
		t.Fatal(err)
	}

	missing := hn.do(http.MethodGet, "/api/artifacts/missing/versions", nil)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing versions: %d", missing.Code)
	}
	list := hn.do(http.MethodGet, "/api/artifacts/"+art.ID+"/versions", nil)
	if list.Code != http.StatusOK {
		t.Fatalf("versions: %d %s", list.Code, list.Body.String())
	}
	if !strings.Contains(list.Body.String(), `"revision":1`) {
		t.Fatalf("versions body=%s", list.Body.String())
	}
	if strings.Contains(list.Body.String(), `"content"`) {
		t.Fatalf("version list must omit content: %s", list.Body.String())
	}

	badRev := hn.do(http.MethodGet, "/api/artifacts/"+art.ID+"/versions/x/content", nil)
	if badRev.Code != http.StatusBadRequest {
		t.Fatalf("bad rev: %d", badRev.Code)
	}
	gone := hn.do(http.MethodGet, "/api/artifacts/"+art.ID+"/versions/9/content", nil)
	if gone.Code != http.StatusNotFound {
		t.Fatalf("missing rev: %d", gone.Code)
	}
	body := hn.do(http.MethodGet, "/api/artifacts/"+art.ID+"/versions/1/content", nil)
	if body.Code != http.StatusOK {
		t.Fatalf("version content: %d %s", body.Code, body.Body.String())
	}
	if !strings.Contains(body.Body.String(), `"content":"{\"v\":1}"`) && !strings.Contains(body.Body.String(), `"v":1`) {
		t.Fatalf("version content body=%s", body.Body.String())
	}
}

func TestListSandboxes(t *testing.T) {
	hn := newHarness(t)
	w := hn.do(http.MethodGet, "/api/sandboxes", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list sandboxes: %d %s", w.Code, w.Body.String())
	}
}
