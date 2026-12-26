package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"testing"
	"time"

	agentapi "github.com/cocofhu/grasp/plugins/agent/catalog/api"
	"github.com/cocofhu/grasp/plugins/agent/catalog/api/clicatalog"
	"github.com/cocofhu/grasp/plugins/conversation/records/api/sessionstate"
	conversationschema "github.com/cocofhu/grasp/plugins/conversation/records/schema"
	"github.com/cocofhu/grasp/plugins/identity/share"
	shareapi "github.com/cocofhu/grasp/plugins/identity/share/api"
	previewtypes "github.com/cocofhu/grasp/plugins/mcp/api/preview"
	previewsettings "github.com/cocofhu/grasp/plugins/preview/settings"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/records/api/sandboxstate"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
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
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(ticket) || body["sessionId"] != sessionID {
		t.Fatal("ticket does not match the expected response scope")
	}
	claims, ok := hn.h.Embed.PeekTicket(context.Background(), ticket)
	if !ok || shareapi.EmbedKind(claims.Kind) != shareapi.EmbedConversation || claims.SessionID != sessionID {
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
	if !regexp.MustCompile(`^gse_[0-9a-f]{32}$`).MatchString(token) || body["kind"] != string(shareapi.EmbedConversation) || body["sessionId"] != sessionID {
		t.Fatal("redeemed session does not match expected response scope")
	}
	claims, ok := hn.h.Embed.LookupSession(context.Background(), token)
	if !ok || shareapi.EmbedKind(claims.Kind) != shareapi.EmbedConversation || claims.SessionID != sessionID {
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

	preview := hn.agentPreview()
	hn.h.Preview = preview
	const sessionID = "contract-conversation-session"
	project := "contract-project"
	sb := sandboxschema.Sandbox{
		Name: sandboxtest.LocalID("contract-share-box"), ProjectOwner: "admin", ProjectID: project, Status: sandboxstate.SandboxStatusRunning,
	}
	if err := hn.db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	if err := hn.db.Create(&conversationschema.Conversation{ID: sessionID, UserID: "admin", AgentName: "share-agent", ProjectID: project, SpaceID: "root", SandboxID: sb.ID, Status: sessionstate.Running}).Error; err != nil {
		t.Fatal(err)
	}
	if err := hn.agents.Save(agentapi.Agent{Name: "share-agent", AcpBackend: clicatalog.BackendCursor, Capabilities: testPreviewCaps}); err != nil {
		t.Fatal(err)
	}
	if err := preview.ReplacePreview(t.Context(), previewtypes.PreviewPort{
		SessionID: sessionID, Port: 18080, ProxyURL: "/preview/" + sessionID + "/18080/", Label: "Direct",
		SandboxName: sb.Name, Healthy: true, ExposeStrategy: previewsettings.StrategySubdomain, ExposeKey: embedKey,
	}); err != nil {
		t.Fatal(err)
	}

	ticketPath := "/api/conversations/" + sessionID + "/embed-ticket"
	start := time.Now()
	w := hn.do(http.MethodPost, ticketPath, nil)
	if !embedSelected() {
		assertEmbedRouteAbsent(t, w, ticketPath)
		const sessionPath = "/embed-api/session"
		assertEmbedRouteAbsent(t, hn.doEmbed(http.MethodPost, sessionPath, nil, redeemHeaders()), sessionPath)
		return
	}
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
