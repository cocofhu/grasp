package handlers_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/cocofhu/grasp/internal/plugintest"
	"github.com/cocofhu/grasp/plugins/agent/api/grants"
	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	artifactschema "github.com/cocofhu/grasp/plugins/artifact/schema"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/attachments"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	embedapi "github.com/cocofhu/grasp/plugins/page-harness/embed/api"
	previewsettings "github.com/cocofhu/grasp/plugins/preview/settings"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/storage/blob"
)

func TestConversationEmbedBindsToCurrentOwnedSandbox(t *testing.T) {
	hn := newHarness(t)

	preview := hn.agentPreview()
	hn.h.Preview = preview
	if err := hn.agents.Save(agentapi.Agent{Name: "conversation-preview-agent", AcpBackend: clicatalog.BackendCursor, Capabilities: &grants.AgentCapabilities{
		Tools: []string{grants.ToolSetPreview},
	}}); err != nil {
		t.Fatal(err)
	}
	const sessionID = "conversation-embed-session"
	project := "embed"
	sb := sandboxschema.Sandbox{Name: sandboxtest.LocalID("conversation-embed-sandbox"), ProjectOwner: "admin", ProjectID: project, Status: "running"}
	if err := hn.db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	row := conversationschema.Conversation{ID: sessionID, UserID: "admin", ProjectID: project, SpaceID: "root", AgentName: "conversation-preview-agent", SandboxID: sb.ID, Status: sessionstate.Running}
	if err := hn.db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	hn.h.Blobs = blob.NewMemory()
	attachment, err := hn.h.Blobs.Put(context.Background(), strings.NewReader("attached content"), blob.Meta{MimeType: "text/plain"})
	if err != nil {
		t.Fatal(err)
	}
	for id, owner := range map[string]string{"history": sessionID, "unrelated-history": "unrelated-session"} {
		if err := hn.db.Create(&conversationschema.ConversationMessage{
			ID: id, SessionID: owner, Role: "user", Content: "existing Conversation history",
			Images: []blob.PromptImage{{Ref: attachment.String()}},
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := preview.ReplacePreview(t.Context(), previewtypes.PreviewPort{
		SessionID: sessionID, Port: 8899, ProxyURL: "/preview/" + sessionID + "/8899/", ExposeStrategy: previewsettings.StrategySubdomain, ExposeKey: embedKey, SandboxName: sb.Name, Healthy: true,
	}); err != nil {
		t.Fatal(err)
	}
	path := "/embed-api/conversations/" + sessionID
	if !embedSelected() {
		origin := "/embed-api/origin/" + sessionID
		assertEmbedRouteAbsent(t, hn.doEmbed(http.MethodGet, origin, nil, nil), origin)
		assertEmbedRouteAbsent(t, hn.doEmbed(http.MethodGet, path, nil, nil), path)
		return
	}
	token := issueOwnedEmbedToken(t, hn, &row)
	resources := []string{"/messages"}
	if plugintest.Selected("artifact") {
		requireConversationEmbedArtifacts(t, hn, path, sessionID, token)
		resources = append(resources, "/artifacts")
	}
	sibling := conversationschema.Conversation{ID: "sibling", UserID: "admin", AgentName: row.AgentName, ProjectID: project, SpaceID: "root", SandboxID: sb.ID, Status: sessionstate.Running}
	seedM4HTTPRows(t, hn, &sibling)
	for _, sub := range resources {
		if w := hn.doEmbed(http.MethodGet, "/embed-api/conversations/"+sibling.ID+sub, nil, bearerHeader(token)); w.Code != http.StatusUnauthorized {
			t.Fatalf("sibling access %s: %d", sub, w.Code)
		}
	}
	requireConversationEmbedHistory(t, hn, path, token, attachment.String())
	for _, field := range []string{"project_id", "project_owner"} {
		if err := hn.db.Model(&sb).Update(field, "other").Error; err != nil {
			t.Fatal(err)
		}
		if w := hn.doEmbed(http.MethodGet, path+resources[len(resources)-1], nil, bearerHeader(token)); w.Code != http.StatusUnauthorized {
			t.Fatalf("wrong %s: %d", field, w.Code)
		}
		if err := hn.db.Model(&sb).Updates(map[string]any{"project_id": project, "project_owner": "admin"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := hn.db.Model(&row).Update("sandbox_id", sb.ID+1).Error; err != nil {
		t.Fatal(err)
	}
	if w := hn.doEmbed(http.MethodGet, path+"/messages", nil, bearerHeader(token)); w.Code != http.StatusUnauthorized {
		t.Fatalf("superseded sandbox: %d", w.Code)
	}
}

func requireConversationEmbedArtifacts(t *testing.T, hn *harness, path, sessionID, token string) {
	t.Helper()
	artifactsPath := path + "/artifacts"
	emptyArtifacts := hn.doEmbed(http.MethodGet, artifactsPath, nil, bearerHeader(token))
	requireArtifactContract(t, emptyArtifacts, "embed_empty", http.StatusOK)
	stamp := artifactContractStamp
	seedArtifactContractRows(t, hn, &artifactschema.Artifact{
		ID: "embedded-note", SessionID: sessionID, Name: "note.txt", Kind: attachments.ArtifactKindText, Content: "hidden payload", SizeBytes: 14,
		CreatedAt: stamp, UpdatedAt: stamp,
	})
	artifacts := hn.doEmbed(http.MethodGet, artifactsPath, nil, bearerHeader(token))
	requireArtifactContract(t, artifacts, "embed_metadata", http.StatusOK)
	denied := hn.doEmbed(http.MethodGet, "/embed-api/conversations/another-session/artifacts", nil, bearerHeader(token))
	requireArtifactContract(t, denied, "embed_wrong_session", http.StatusUnauthorized)
	for _, w := range []*httptest.ResponseRecorder{emptyArtifacts, artifacts, denied} {
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("artifact embed cache header: %v", w.Header())
		}
	}
}

func TestConversationEmbedChatDisconnectsWhenSandboxChanges(t *testing.T) {
	hn := newHarness(t)

	hn.h.Preview = newPreviewFixture(hn.db, hn.mgr)

	project := "original-project"
	sb := sandboxschema.Sandbox{
		Name: sandboxtest.LocalID("original-sandbox"), ProjectOwner: "admin", ProjectID: project, Status: sandboxstate.SandboxStatusRunning,
	}
	if err := hn.db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	session := conversationschema.Conversation{
		ID: "conversation-preview-session", UserID: "admin", ProjectID: project, SpaceID: "root", AgentName: "conversation-agent", SandboxID: sb.ID, Status: sessionstate.Running,
	}
	if err := hn.db.Create(&session).Error; err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(hn.r)
	defer server.Close()
	path := "/embed-api/conversations/" + session.ID + "/chat"
	if !embedSelected() {
		assertEmbedSocketAbsent(t, server, path)
		return
	}
	ticket, _, err := hn.drawer.IssueTicket(context.Background(), embedapi.EmbedClaims{
		Kind: embedapi.EmbedConversation, SessionID: session.ID, Username: session.UserID, GraspOrigin: server.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, token, _, err := hn.drawer.ExchangeTicket(context.Background(), ticket)
	if err != nil {
		t.Fatal(err)
	}
	dialer := websocket.Dialer{Subprotocols: []string{"grasp-conversation-embed", token}}
	socket, _, err := dialer.Dial(wsURL(server.URL, path), http.Header{"Origin": {server.URL}})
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

	// A stream must drop a changed sandbox binding before delivering
	// subsequent status frames.
	if err := hn.db.Model(&sb).Update("project_id", "retired").Error; err != nil {
		t.Fatal(err)
	}
	replacement := sandboxschema.Sandbox{
		Name: sandboxtest.LocalID("replacement-sandbox"), ProjectOwner: "admin", ProjectID: project, Status: sandboxstate.SandboxStatusRunning,
	}
	if err := hn.db.Create(&replacement).Error; err != nil {
		t.Fatal(err)
	}
	if err := hn.db.Model(&session).Update("sandbox_id", replacement.ID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := hn.conversationService().Close(t.Context(), session.ID, session.UserID); err != nil {
		t.Fatal(err)
	}

	_ = socket.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		var frame struct {
			Event string
		}
		err = socket.ReadJSON(&frame)
		if err != nil {
			break
		}
		if frame.Event != "queue_state" {
			t.Fatalf("unexpected frame after the sandbox changed: %v", frame)
		}
	}
	var closed *websocket.CloseError
	if !errors.As(err, &closed) {
		t.Fatalf("wanted WebSocket to close when sandbox changed, got %v", err)
	}
}

func requireConversationEmbedHistory(t *testing.T, hn *harness, path, token, attachment string) {
	t.Helper()
	if w := hn.doEmbed(http.MethodGet, path+"/messages", nil, bearerHeader(token)); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "existing Conversation history") {
		t.Fatalf("history: %d %s", w.Code, w.Body)
	}
	if w := hn.doEmbed(http.MethodGet, path+"/messages?limit=20", nil, bearerHeader(token)); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), "existing Conversation history") || parseJSON(t, w)["hasMore"] != false {
		t.Fatalf("history page: %d %s", w.Code, w.Body)
	}
	if w := hn.doEmbed(http.MethodGet, path+"/messages?limit=x", nil, bearerHeader(token)); w.Code != http.StatusBadRequest {
		t.Fatalf("bad limit: %d %s", w.Code, w.Body)
	}
	if w := hn.doEmbed(http.MethodGet, "/embed-api/conversations/another-session/messages", nil, bearerHeader(token)); w.Code != http.StatusUnauthorized {
		t.Fatalf("another session: %d", w.Code)
	}

	attachmentPath := "/blobs/" + strings.TrimPrefix(attachment, "blob:")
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
	dialer := websocket.Dialer{Subprotocols: []string{"grasp-conversation-embed", token}}
	socket, _, err := dialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+path+"/chat", http.Header{"Origin": []string{server.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = socket.Close() }()
	_ = socket.SetReadDeadline(time.Now().Add(3 * time.Second))
	var frame map[string]any
	if err := socket.ReadJSON(&frame); err != nil || frame["event"] != "queue_state" || socket.Subprotocol() != "grasp-conversation-embed" {
		t.Fatalf("initial socket frame: event=%v err=%v", frame["event"], err)
	}

}

func issueOwnedEmbedToken(t *testing.T, hn *harness, row *conversationschema.Conversation) string {
	t.Helper()
	sessionID := row.ID
	ticketPath := "/api/conversations/" + sessionID + "/embed-ticket"
	if err := hn.db.Model(row).Update("user_id", "other-user").Error; err != nil {
		t.Fatal(err)
	}
	if w := hn.do(http.MethodPost, ticketPath, nil); w.Code != http.StatusNotFound {
		t.Fatalf("another user's ticket: %d %s", w.Code, w.Body)
	}
	if err := hn.db.Model(row).Update("user_id", "admin").Error; err != nil {
		t.Fatal(err)
	}
	issued := hn.do(http.MethodPost, ticketPath, nil)
	if issued.Code != http.StatusOK {
		t.Fatalf("ticket: %d %s", issued.Code, issued.Body)
	}
	ticket, _ := parseJSON(t, issued)["ticket"].(string)
	originPath := "/embed-api/origin/" + sessionID
	for _, path := range []string{originPath, originPath + "?ticket=invalid",
		"/embed-api/origin/other?ticket=" + ticket} {
		if w := hn.doEmbed(http.MethodGet, path, nil, nil); w.Code != http.StatusNotFound {
			t.Fatalf("unscoped injector lookup: %d", w.Code)
		}
	}
	origin := hn.doEmbed(http.MethodGet, originPath+"?ticket="+ticket, nil, nil)
	if origin.Code != http.StatusOK || parseJSON(t, origin)["kind"] != string(embedapi.EmbedConversation) {
		t.Fatalf("injector origin: %d %s", origin.Code, origin.Body)
	}
	claims := redeem(t, hn, ticket)
	token, _ := claims["token"].(string)
	if claims["kind"] != string(embedapi.EmbedConversation) || claims["sessionId"] != sessionID || token == "" {
		t.Fatalf("wrong claims: kind=%v session=%v", claims["kind"], claims["sessionId"])
	}
	return token
}
