package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/clicatalog"
	conversationschema "github.com/cocofhu/grasp/internal/conversation/schema"
	"github.com/cocofhu/grasp/internal/gateway/sandboxtest"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/previewexpose"
	sandboxschema "github.com/cocofhu/grasp/internal/sandbox/schema"
	"github.com/cocofhu/grasp/internal/share"
)

func shareContractJSON(t *testing.T, w *httptest.ResponseRecorder, status int) map[string]any {
	t.Helper()
	if w.Code != status || w.Header().Get("Content-Type") != "application/json; charset=utf-8" || w.Header().Get("Set-Cookie") != "" {
		t.Fatalf("status=%d headers=%v body=%s, want status %d JSON", w.Code, w.Header(), w.Body, status)
	}
	return parseJSON(t, w)
}

func requireShareContract(t *testing.T, sample string, actual map[string]any) {
	t.Helper()
	data, err := os.ReadFile("testdata/share_http_contract.json")
	if err != nil {
		t.Fatal(err)
	}
	var snapshots map[string]map[string]any
	if err := json.Unmarshal(data, &snapshots); err != nil {
		t.Fatal(err)
	}
	want, ok := snapshots[sample]
	if !ok || !reflect.DeepEqual(actual, want) {
		t.Fatalf("%s: got %#v, want %#v", sample, actual, want)
	}
}

func shareContractExpiry(t *testing.T, body map[string]any, expiry time.Time, min, max time.Time) {
	t.Helper()
	raw, _ := body["expiresAt"].(string)
	actual, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil || !actual.Equal(expiry) || actual.Before(min) || actual.After(max) {
		t.Fatalf("expiresAt=%v, persisted %s, expected interval [%s,%s] (%v)", raw, expiry, min, max, err)
	}
	body["expiresAt"] = "<persisted-expiry>"
}

func normalizeShareContractEmbedTicket(t *testing.T, hn *harness, body map[string]any, sessionID string, start time.Time) string {
	t.Helper()
	ticket, _ := body["ticket"].(string)
	if !share.ValidEmbedTicketShape(ticket) || body["sessionId"] != sessionID {
		t.Fatal("ticket does not match the expected response scope")
	}
	claims, ok := hn.h.Embed.PeekTicket(context.Background(), ticket)
	if !ok || models.EmbedKind(claims.Kind) != models.EmbedKindConversation || claims.SessionID != sessionID {
		t.Fatal("ticket does not match the persisted claims")
	}
	shareContractExpiry(t, body, claims.ExpiresAt, start.Add(share.EmbedTicketTTL), time.Now().Add(share.EmbedTicketTTL))
	if claims.Username != "admin" {
		t.Fatal("Conversation ticket is not bound to the session owner")
	}
	body["ticket"] = "<persisted-ticket>"
	return ticket
}

func redeemShareContractTicket(t *testing.T, hn *harness, ticket, sessionID string, sample string) {
	t.Helper()
	request := map[string]string{"ticket": ticket}
	start := time.Now()
	w := hn.doEmbed(http.MethodPost, "/embed-api/session", request, redeemHeaders())
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("embed session cache headers: %v", w.Header())
	}
	body := shareContractJSON(t, w, http.StatusOK)
	token, _ := body["token"].(string)
	if !share.IsEmbedSessionToken(token) || body["kind"] != string(models.EmbedKindConversation) || body["sessionId"] != sessionID {
		t.Fatal("redeemed session does not match expected response scope")
	}
	claims, ok := hn.h.Embed.LookupSession(context.Background(), token)
	if !ok || models.EmbedKind(claims.Kind) != models.EmbedKindConversation || claims.SessionID != sessionID {
		t.Fatal("redeemed session does not match the persisted claims")
	}
	ttl := share.EmbedSessionTTL
	shareContractExpiry(t, body, claims.ExpiresAt, start.Add(ttl), time.Now().Add(ttl))
	if claims.Username != "admin" {
		t.Fatal("Conversation embed session is not bound to the session owner")
	}
	body["token"] = "<persisted-session-token>"
	requireShareContract(t, sample, body)
}

func TestConversationEmbedHTTPContracts(t *testing.T) {
	hn := newHarness(t)

	preview := newPreviewFixture(hn.db, hn.mgr)
	preview.SetAgentsForTest(hn.h.Agents)
	hn.h.Preview = preview
	hn.host.SetPreviewStore(preview)
	hn.host.SetPreviewSandboxOps(preview)
	const sessionID = "contract-conversation-session"
	project := "contract-project"
	sb := sandboxschema.Sandbox{
		Name: sandboxtest.LocalID("contract-share-box"), ProjectOwner: "admin", ProjectID: &project, Status: models.SandboxStatusRunning,
	}
	if err := hn.db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	if err := hn.db.Create(&conversationschema.Conversation{ID: sessionID, UserID: "admin", AgentName: "share-agent", ProjectID: project, SpaceID: "root", SandboxID: sb.ID, Status: models.ConversationStatusRunning}).Error; err != nil {
		t.Fatal(err)
	}
	if err := hn.h.Agents.Save(agentapi.Agent{Name: "share-agent", AcpBackend: clicatalog.BackendCursor, Capabilities: testPreviewCaps}); err != nil {
		t.Fatal(err)
	}
	if err := preview.ReplacePreview(mcp.PreviewPort{
		SessionID: sessionID, Port: 18080, Label: "Direct", Host: strings.TrimRight(embedDirectURL, "/"),
		SandboxName: sb.Name, Healthy: true, ExposeStrategy: previewexpose.StrategySubdomain, ExposeKey: embedKey,
	}); err != nil {
		t.Fatal(err)
	}

	manage := "/api/conversations/" + sessionID
	start := time.Now()
	w := hn.do(http.MethodPost, manage+"/embed-ticket", nil)
	body := shareContractJSON(t, w, http.StatusOK)
	conversationTicket := normalizeShareContractEmbedTicket(t, hn, body, sessionID, start)
	requireShareContract(t, "conversation_embed_ticket", body)
	request := map[string]string{"ticket": conversationTicket}
	denied := hn.doEmbed(http.MethodPost, "/embed-api/session", request, map[string]string{"Origin": "http://" + publicHost})
	requireShareContract(t, "embed_csrf", shareContractJSON(t, denied, http.StatusForbidden))
	redeemShareContractTicket(t, hn, conversationTicket, sessionID, "conversation_embed_session")
	replayed := hn.doEmbed(http.MethodPost, "/embed-api/session", request, redeemHeaders())
	if replayed.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("ticket replay cache headers: %v", replayed.Header())
	}
	requireShareContract(t, "embed_ticket_invalid", shareContractJSON(t, replayed, http.StatusUnauthorized))
}
