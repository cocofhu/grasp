package handlers_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"

	"github.com/cocofhu/grasp/internal/blob"
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	shareapi "github.com/cocofhu/grasp/internal/share/api"
	"github.com/gorilla/websocket"
)

func TestSoloEmbedBindsToCurrentOwnedSandbox(t *testing.T) {
	hn := newHarness(t)
	hn.h.Solo = solosession.NewSoloService(hn.db, nil, hn.h.Agents, nil)
	preview := newPreviewFixture(hn.db, hn.mgr)
	preview.SetAgentsForTest(hn.h.Agents)
	hn.h.Preview = preview
	hn.host.SetPreviewStore(preview)
	hn.host.SetPreviewSandboxOps(preview)
	if err := hn.h.Agents.Save(agentapi.Agent{Name: "solo-preview-agent", AcpBackend: clicatalog.BackendCursor, Capabilities: &models.AgentCapabilities{
		Interaction: models.InteractionAuto, Tools: []string{models.ToolSetPreview},
	}}); err != nil {
		t.Fatal(err)
	}
	const runID, sessionID = "solo-embed-run", "solo-embed-session"
	sb := models.Sandbox{Name: "solo-embed-sandbox", RunID: runID, ThreadID: sessionID, Profile: "solo-preview-agent", Purpose: models.SandboxPurposeSolo, Status: "running"}
	if err := hn.db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	row := models.SoloSession{ID: sessionID, UserID: "admin", AgentName: sb.Profile, SandboxID: sb.ID, Status: models.SoloStatusRunning}
	if err := hn.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	hn.h.Blobs = blob.NewMemory()
	attachment, err := hn.h.Blobs.Put(context.Background(), strings.NewReader("attached content"), blob.Meta{MimeType: "text/plain"})
	if err != nil {
		t.Fatal(err)
	}
	for id, owner := range map[string]string{"history": sessionID, "unrelated-history": "unrelated-session"} {
		if err := hn.db.Create(&models.SoloMessage{
			ID: id, SessionID: owner, Role: "user", Content: "existing Solo history",
			Images: []models.PromptImage{{Ref: attachment.String()}},
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := preview.ReplacePreview(mcp.PreviewPort{
		RunID: runID, NodeID: "solo", Port: 8899, SandboxName: sb.Name, Host: strings.TrimRight(embedDirectURL, "/"), Healthy: true,
	}); err != nil {
		t.Fatal(err)
	}
	ticketPath := "/api/solo/sessions/" + sessionID + "/embed-ticket"
	if err := hn.db.Model(&row).Update("user_id", "other-user").Error; err != nil {
		t.Fatal(err)
	}
	if w := hn.do(http.MethodPost, ticketPath, nil); w.Code != http.StatusNotFound {
		t.Fatalf("another user's ticket: %d %s", w.Code, w.Body)
	}
	if err := hn.db.Model(&row).Update("user_id", "admin").Error; err != nil {
		t.Fatal(err)
	}
	issued := hn.do(http.MethodPost, ticketPath, nil)
	if issued.Code != http.StatusOK {
		t.Fatalf("ticket: %d %s", issued.Code, issued.Body)
	}
	ticket, _ := parseJSON(t, issued)["ticket"].(string)
	originPath := "/embed-api/origin/" + runID
	for _, path := range []string{originPath + "?ticket=" + ticket, originPath + "?nodeId=other&ticket=" + ticket,
		"/embed-api/origin/other?nodeId=solo&ticket=" + ticket} {
		if w := hn.doEmbed(http.MethodGet, path, nil, nil); w.Code != http.StatusNotFound {
			t.Fatalf("unscoped injector lookup: %d", w.Code)
		}
	}
	origin := hn.doEmbed(http.MethodGet, originPath+"?nodeId=solo&ticket="+ticket, nil, nil)
	if origin.Code != http.StatusOK || parseJSON(t, origin)["kind"] != string(models.EmbedKindSolo) {
		t.Fatalf("injector origin: %d %s", origin.Code, origin.Body)
	}
	claims := redeem(t, hn, ticket)
	token, _ := claims["token"].(string)
	if claims["kind"] != string(models.EmbedKindSolo) || claims["runId"] != runID || token == "" {
		t.Fatalf("wrong claims: kind=%v run=%v", claims["kind"], claims["runId"])
	}
	path := "/embed-api/solo/" + runID
	requireSoloEmbedArtifacts(t, hn, path, runID, sessionID, token)
	if w := hn.doEmbed(http.MethodGet, path+"/messages", nil, bearerHeader(token)); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "existing Solo history") {
		t.Fatalf("history: %d %s", w.Code, w.Body)
	}
	if w := hn.doEmbed(http.MethodGet, path+"/messages?limit=20", nil, bearerHeader(token)); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), "existing Solo history") || parseJSON(t, w)["hasMore"] != false {
		t.Fatalf("history page: %d %s", w.Code, w.Body)
	}
	if w := hn.doEmbed(http.MethodGet, path+"/messages?limit=x", nil, bearerHeader(token)); w.Code != http.StatusBadRequest {
		t.Fatalf("bad limit: %d %s", w.Code, w.Body)
	}
	if w := hn.doEmbed(http.MethodGet, "/embed-api/solo/another-run/messages", nil, bearerHeader(token)); w.Code != http.StatusUnauthorized {
		t.Fatalf("another run: %d", w.Code)
	}

	attachmentPath := "/blobs/" + strings.TrimPrefix(attachment.String(), "blob:")
	if w := hn.doEmbed(http.MethodGet, path+"/messages/history"+attachmentPath, nil, bearerHeader(token)); w.Code != http.StatusOK || w.Body.String() != "attached content" {
		t.Fatalf("authorized attachment: %d %s", w.Code, w.Body)
	}
	rangeHeaders := bearerHeader(token)
	rangeHeaders["Range"] = "bytes=0-7"
	if w := hn.doEmbed(http.MethodGet, path+"/messages/history"+attachmentPath, nil, rangeHeaders); w.Code != http.StatusPartialContent || w.Body.String() != "attached" {
		t.Fatalf("authorized attachment range: %d %s", w.Code, w.Body)
	}
	if w := hn.doEmbed(http.MethodGet, path+"/messages/unrelated-history"+attachmentPath, nil, rangeHeaders); w.Code != http.StatusNotFound {
		t.Fatalf("unrelated attachment range: %d", w.Code)
	}
	if w := hn.doEmbed(http.MethodGet, path+"/messages/unrelated-history"+attachmentPath, nil, bearerHeader(token)); w.Code != http.StatusNotFound {
		t.Fatalf("unrelated attachment: %d", w.Code)
	}

	server := httptest.NewServer(hn.r)
	defer server.Close()
	dialer := websocket.Dialer{Subprotocols: []string{"grasp-solo-embed", token}}
	socket, _, err := dialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+path+"/chat", http.Header{"Origin": []string{server.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = socket.Close() }()
	_ = socket.SetReadDeadline(time.Now().Add(3 * time.Second))
	var frame map[string]any
	if err := socket.ReadJSON(&frame); err != nil || frame["event"] != "queue_state" || socket.Subprotocol() != "grasp-solo-embed" {
		t.Fatalf("initial socket frame: event=%v err=%v", frame["event"], err)
	}

	if err := hn.db.Model(&row).Update("sandbox_id", sb.ID+1).Error; err != nil {
		t.Fatal(err)
	}
	if w := hn.doEmbed(http.MethodGet, path+"/messages", nil, bearerHeader(token)); w.Code != http.StatusUnauthorized {
		t.Fatalf("superseded sandbox: %d", w.Code)
	}
}

func requireSoloEmbedArtifacts(t *testing.T, hn *harness, path, runID, sessionID, token string) {
	t.Helper()
	artifactsPath := path + "/artifacts"
	emptyArtifacts := hn.doEmbed(http.MethodGet, artifactsPath, nil, bearerHeader(token))
	requireArtifactContract(t, emptyArtifacts, "embed_empty", http.StatusOK)
	stamp := artifactContractStamp
	seedArtifactContractRows(t, hn, &models.Artifact{
		ID: "embedded-note", RunID: runID, NodeID: "solo", SessionID: sessionID, Name: "note.txt", Kind: models.ArtifactKindText, Content: "hidden payload", SizeBytes: 14,
		CreatedAt: stamp, UpdatedAt: stamp,
	})
	artifacts := hn.doEmbed(http.MethodGet, artifactsPath, nil, bearerHeader(token))
	requireArtifactContract(t, artifacts, "embed_metadata", http.StatusOK)
	denied := hn.doEmbed(http.MethodGet, "/embed-api/solo/another-run/artifacts", nil, bearerHeader(token))
	requireArtifactContract(t, denied, "embed_wrong_run", http.StatusUnauthorized)
	for _, w := range []*httptest.ResponseRecorder{emptyArtifacts, artifacts, denied} {
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("artifact embed cache header: %v", w.Header())
		}
	}
}

func TestSoloEmbedChatDisconnectsWhenSandboxChanges(t *testing.T) {
	hn := newHarness(t)
	hn.h.Solo = solosession.NewSoloService(hn.db, hn.sandboxService(), hn.h.Agents, nil)
	hn.h.Preview = newPreviewFixture(hn.db, hn.mgr)

	sb := models.Sandbox{
		Name: "original-sandbox", RunID: "solo-preview-run", ThreadID: "solo-preview-session",
		Profile: "solo-agent", Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusRunning,
	}
	if err := hn.db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	session := models.SoloSession{
		ID: sb.ThreadID, UserID: "admin", AgentName: sb.Profile, SandboxID: sb.ID, Status: models.SoloStatusRunning,
	}
	if err := hn.db.Create(&session).Error; err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(hn.r)
	defer server.Close()
	ticket, _, err := hn.h.Embed.IssueTicket(context.Background(), shareapi.EmbedClaims{
		Kind: shareapi.EmbedSolo, RunID: sb.RunID, NodeID: "solo", Username: session.UserID, GraspOrigin: server.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, token, _, err := hn.h.Embed.ExchangeTicket(context.Background(), ticket)
	if err != nil {
		t.Fatal(err)
	}
	dialer := websocket.Dialer{Subprotocols: []string{"grasp-solo-embed", token}}
	socket, _, err := dialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/embed-api/solo/"+sb.RunID+"/chat", http.Header{"Origin": {server.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = socket.Close() }()

	requireFrame := func(event string) {
		t.Helper()
		_ = socket.SetReadDeadline(time.Now().Add(3 * time.Second))
		var frame struct {
			Event     string
			Status    string
			SandboxID uint
		}
		if err := socket.ReadJSON(&frame); err != nil {
			t.Fatalf("read %s frame: %v", event, err)
		}
		if frame.Event != event || frame.Status != "running" || frame.SandboxID != sb.ID {
			t.Fatalf("wanted %s for running sandbox %d, got %+v", event, sb.ID, frame)
		}
	}
	requireFrame("queue_state")

	// A provider pause publishes a status frame while the Solo session stays running.
	hn.fg.SetStatus(sb.Name, "stopped")
	hn.sandboxService().ReleaseVanishedSoloSandboxes(t.Context())
	requireFrame("status")

	replacement := models.Sandbox{
		Name: "replacement-sandbox", RunID: sb.RunID, ThreadID: sb.ThreadID,
		Profile: sb.Profile, Purpose: models.SandboxPurposeSolo, Status: models.SandboxStatusRunning,
	}
	if err := hn.db.Create(&replacement).Error; err != nil {
		t.Fatal(err)
	}
	if err := hn.db.Model(&session).Update("sandbox_id", replacement.ID).Error; err != nil {
		t.Fatal(err)
	}
	hn.fg.SetStatus(sb.Name, "running")
	hn.fg.SetStatus(replacement.Name, "stopped")
	hn.sandboxService().ReleaseVanishedSoloSandboxes(t.Context())

	_ = socket.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, _, err = socket.ReadMessage()
	var closed *websocket.CloseError
	if !errors.As(err, &closed) {
		t.Fatalf("wanted WebSocket to close when sandbox changed, got %v", err)
	}
}
