package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
)

func TestSoloResourcesUseCurrentOwnedSandbox(t *testing.T) {
	hn := newHarness(t)
	hn.h.Solo = solosession.NewSoloService(hn.db, nil, hn.h.Agents, nil)
	preview := newPreviewFixture(hn.db, nil)
	hn.host.SetPreviewStore(preview)
	hn.host.SetArtifactPreviewHook(preview.PinSoloArtifact)

	if err := hn.h.Agents.Save(agentapi.Agent{Name: "agent", AcpBackend: clicatalog.BackendCursor}); err != nil {
		t.Fatal(err)
	}
	const runID = "current"
	token := mcp.NewToken()
	hn.host.SetActiveNode(runID, "solo", &models.AgentCapabilities{Tools: []string{models.ToolSetArtifactPreview}}, "")
	sb := models.Sandbox{Name: "current-sandbox", ProjectID: new("current-project"), ProjectOwner: "admin", Token: "guest", Purpose: models.SandboxPurposeSolo, Status: "running"}
	if err := hn.db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	row := models.SoloSession{ID: runID, UserID: "admin", ProjectID: *sb.ProjectID, ChatID: "worker", ToolToken: token, AgentName: "agent", SandboxID: sb.ID, Status: models.SoloStatusRunning}
	if err := hn.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := hn.host.WriteArtifact(runID, token, "solo", "demo.html", "<p>demo</p>", "html"); err != nil {
		t.Fatal(err)
	}
	if err := preview.ReplacePreview(mcp.PreviewPort{RunID: runID, NodeID: "solo", Port: 8899, Healthy: true}); err != nil {
		t.Fatal(err)
	}
	hn.host.PutPreviewPortForTest(runID, "solo", 5173, "second app")

	pin := func() bool {
		t.Helper()
		_, body := hn.host.ServeRPC(runID, token, []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"set_artifact_preview","arguments":{"name":"demo.html"}}}`))
		var response struct {
			Result *struct {
				IsError bool `json:"isError"`
			} `json:"result"`
		}
		if err := json.Unmarshal(body, &response); err != nil || response.Result == nil {
			t.Fatalf("pin response: %s (%v)", body, err)
		}
		return !response.Result.IsError
	}
	if !pin() || !pin() {
		t.Fatal("pinning an existing Solo artifact should be idempotent")
	}

	path := "/api/solo/sessions/current/resources"
	var resources struct {
		RunID           string
		PreviewArtifact string
		Artifacts       []models.Artifact
		Preview         *mcp.PreviewPort
	}
	res := hn.do(http.MethodGet, path, nil)
	if err := json.Unmarshal(res.Body.Bytes(), &resources); err != nil || res.Code != http.StatusOK ||
		resources.RunID != runID || resources.PreviewArtifact != "demo.html" ||
		len(resources.Artifacts) != 1 || resources.Artifacts[0].Name != "demo.html" ||
		resources.Preview == nil || resources.Preview.Port != 5173 {
		t.Fatalf("resources: %d %s (%v)", res.Code, res.Body, err)
	}

	next := row
	next.ID, next.ToolToken, next.ChatID = "solo-next", mcp.NewToken(), "second-worker"
	if err := hn.db.Create(&next).Error; err != nil {
		t.Fatal(err)
	}
	if err := hn.db.Model(&row).Update("tool_token", mcp.NewToken()).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := hn.host.WriteArtifact(runID, token, models.SoloNodeID, "rejected.txt", "revoked", "text"); err == nil {
		t.Fatal("the replaced session token still authorized")
	}
	if _, err := hn.h.Arts.SaveFile(context.Background(), next.ID, "solo", "retained.txt", next.ID, strings.NewReader("retained file")); err != nil {
		t.Fatal(err)
	}
	res = hn.do(http.MethodGet, "/api/solo/sessions/solo-next/resources", nil)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "solo-next") || strings.Contains(res.Body.String(), "demo.html") || !strings.Contains(res.Body.String(), "retained.txt") {
		t.Fatalf("other conversation in shared sandbox: %d %s", res.Code, res.Body)
	}

	if err := hn.db.Model(&row).Update("user_id", "other-user").Error; err != nil {
		t.Fatal(err)
	}
	if res := hn.do(http.MethodGet, path, nil); res.Code != http.StatusNotFound {
		t.Fatalf("another user's resources: %d %s", res.Code, res.Body)
	}
}
