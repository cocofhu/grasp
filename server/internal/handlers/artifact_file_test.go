package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/filestore"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/preview"
	"github.com/cocofhu/grasp/internal/sandboxops"
	"github.com/cocofhu/grasp/internal/solo"
)

func TestArtifactFileMCPDeliveryAndHTTPRange(t *testing.T) {
	h := newHarness(t)
	caps := &models.AgentCapabilities{Tools: []string{"send_file", "send_artifact"}}
	if err := h.h.Agents.Save(agentapi.Agent{Name: "files", AcpBackend: clicatalog.BackendCursor, Capabilities: caps}); err != nil {
		t.Fatal(err)
	}
	project := "deliveries"
	sb := models.Sandbox{Name: "delivery-sandbox", ProjectID: &project, ProjectOwner: "admin", Status: models.SandboxStatusRunning, Purpose: models.SandboxPurposeSolo}
	seedArtifactContractRows(t, h, &sb)
	token := mcp.NewToken()
	seedArtifactContractRows(t, h, &models.SoloSession{ID: "solo-files", UserID: "admin", AgentName: "files", ChatID: "chat-files", ToolToken: token,
		ProjectID: project, SpaceID: "root", Status: models.SoloStatusRunning, SandboxID: sb.ID})
	arts := artifact.New(h.db, 0).Legacy()
	arts.LockSession = solo.NewRecords(h.db).LockSession
	var source *preview.Service
	delivery := artifact.NewLegacyDelivery(h.db, arts, source.OpenArtifactSource, sandboxops.NewFileDelivery(h.db))
	body := []byte("%PDF-1.7\noriginal report bytes\n")
	delivery.OpenSource = func(_ context.Context, runID, nodeID, path string) (io.ReadCloser, string, error) {
		if runID != "solo-files" || nodeID != "solo" || path != "output/report.pdf" {
			t.Errorf("unexpected source: %s %s %s", runID, nodeID, path)
		}
		return io.NopCloser(bytes.NewReader(body)), "solo-files", nil
	}
	delivery.CurrentTurn = func(string, string) (artifact.Turn, error) {
		return artifact.Turn{SessionID: "solo-files", TurnID: "user-1", SandboxID: sb.ID}, nil
	}
	h.host.SetArtifactFiles(delivery)
	h.host.SetActiveNode("solo-files", "solo", caps, "")
	call := func(tool string, args map[string]any, credential string) (models.ArtifactAttachment, bool, int) {
		t.Helper()
		request, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
		r := httptest.NewRequest("POST", "/mcp/sessions/solo-files", bytes.NewReader(request))
		r.Header.Set("Authorization", "Bearer "+credential)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.r.ServeHTTP(w, r)
		var response struct {
			Result struct {
				IsError bool `json:"isError"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"result"`
		}
		if w.Code != 200 {
			return models.ArtifactAttachment{}, true, w.Code
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if response.Result.IsError {
			return models.ArtifactAttachment{}, true, w.Code
		}
		if len(response.Result.Content) != 1 {
			t.Fatalf("response=%s", w.Body.String())
		}
		var attachment models.ArtifactAttachment
		if err := json.Unmarshal([]byte(response.Result.Content[0].Text), &attachment); err != nil {
			t.Fatal(err)
		}
		return attachment, false, w.Code
	}
	args := map[string]any{"path": "output/report.pdf", "name": "报告.pdf", "caption": "报告"}
	file, isErr, status := call("send_file", args, token)
	if status != 200 || isErr || file.Kind != "pdf" || file.Revision != 1 {
		t.Fatalf("send=%+v error=%v status=%d", file, isErr, status)
	}
	if _, _, status = call("send_file", args, "wrong"); status != http.StatusUnauthorized {
		t.Fatalf("wrong credential status=%d", status)
	}
	duplicate, isErr, _ := call("send_file", args, token)
	if isErr || duplicate != file {
		t.Fatalf("duplicate=%+v error=%v", duplicate, isErr)
	}
	requireArtifactRanges(t, h, file, body)
	first := append([]byte(nil), body...)
	body = []byte("%PDF-1.7\nupdated report bytes\n")
	updated, isErr, _ := call("send_file", args, token)
	if isErr || updated.ArtifactID != file.ArtifactID || updated.Revision != 2 {
		t.Fatalf("updated=%+v error=%v", updated, isErr)
	}
	w := h.do("GET", "/api/artifacts/"+file.ArtifactID+"/download?revision=1", nil)
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), first) {
		t.Fatalf("historical download=%d %q", w.Code, w.Body.Bytes())
	}
	if !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("disposition=%s", w.Header().Get("Content-Disposition"))
	}
	if _, isErr, _ = call("send_artifact", map[string]any{"artifact_id": "missing"}, token); !isErr {
		t.Fatal("sent unknown artifact")
	}
	var reply models.SoloMessage
	if err := h.db.First(&reply, "id = ?", "reply:user-1").Error; err != nil || len(reply.Files) != 2 {
		t.Fatalf("reply=%+v err=%v", reply, err)
	}
}

func requireArtifactRanges(t *testing.T, h *harness, file models.ArtifactAttachment, body []byte) {
	t.Helper()
	var raw string
	if err := h.db.Table("artifacts").Select("content").Where("id = ?", file.ArtifactID).Row().Scan(&raw); err != nil || !filestore.IsRef(raw) {
		t.Fatalf("stored=%q err=%v", raw, err)
	}
	request := httptest.NewRequest("GET", "/api/artifacts/"+file.ArtifactID+"/raw?revision=1", nil)
	request.Header = h.wsHeader()
	request.Header.Set("Range", "bytes=0-7")
	w := httptest.NewRecorder()
	h.r.ServeHTTP(w, request)
	if w.Code != http.StatusPartialContent || !bytes.Equal(w.Body.Bytes(), body[:8]) || !strings.HasPrefix(w.Header().Get("Content-Range"), "bytes 0-7/") {
		t.Fatalf("range status=%d body=%q headers=%v", w.Code, w.Body.Bytes(), w.Header())
	}
	if w.Header().Get("ETag") == "" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("headers=%v", w.Header())
	}
	w = h.do("HEAD", "/api/artifacts/"+file.ArtifactID+"/raw?revision=1", nil)
	if w.Code != 200 || w.Body.Len() != 0 || w.Header().Get("Content-Length") == "" {
		t.Fatalf("HEAD=%d %s", w.Code, w.Body.String())
	}
}
