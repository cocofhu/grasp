package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	gateshare "github.com/cocofhu/grasp/internal/share/presentation"

	"github.com/gorilla/websocket"
)

const embedDirectURL = "http://127.0.0.1:18080/"
const drawerSessionEndpoint = "/embed-api/drawer/session"

func seedDirectPreview(t *testing.T, hn *harness, runID, nodeID string) {
	t.Helper()
	preview := newPreviewFixture(hn.db, hn.mgr)
	hn.h.Preview = preview
	hn.host.SetPreviewStore(preview)
	hn.host.SetPreviewSandboxOps(preview)
	var run models.Run
	if err := hn.db.Where("id = ?", runID).First(&run).Error; err != nil {
		t.Fatal(err)
	}
	if n := run.Graph.FindNode(nodeID); n != nil && !n.Caps.CanPreview() {
		n.Type = "agent"
		n.Caps = testPreviewCaps
	}
	if err := hn.db.Save(&run).Error; err != nil {
		t.Fatal(err)
	}
	if err := preview.ReplacePreview(mcp.PreviewPort{
		RunID: runID, NodeID: nodeID, Port: 18080, Label: "Direct", SandboxName: "sb-" + runID + "-" + nodeID,
		Host: strings.TrimRight(embedDirectURL, "/"), Healthy: true, RegisteredAt: time.Now(),
		Mode: "direct", DirectURL: embedDirectURL,
	}); err != nil {
		t.Fatal(err)
	}
}

func (hn *harness) doEmbed(method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	req.Host = publicHost
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	hn.r.ServeHTTP(w, req)
	return w
}

func redeemHeaders() map[string]string {
	return map[string]string{"X-Grasp-Embed": "1", "Origin": "http://" + publicHost}
}

func issueSessionTicket(t *testing.T, hn *harness, runID, nodeID string) string {
	t.Helper()
	w := hn.do(http.MethodPost, "/api/runs/"+runID+"/nodes/"+nodeID+"/embed-ticket", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("issue: %d %s", w.Code, w.Body.String())
	}
	ticket, _ := parseJSON(t, w)["ticket"].(string)
	if ticket == "" {
		t.Fatalf("no ticket: %s", w.Body.String())
	}
	return ticket
}

func redeem(t *testing.T, hn *harness, ticket string) map[string]any {
	t.Helper()
	w := hn.doEmbed(http.MethodPost, embedRedemptionEndpoint(ticket), map[string]any{"ticket": ticket}, redeemHeaders())
	if w.Code != http.StatusOK {
		t.Fatalf("redeem: %d %s", w.Code, w.Body.String())
	}
	return parseJSON(t, w)
}

func embedRedemptionEndpoint(ticket string) string {
	if strings.HasPrefix(ticket, "gdt_") {
		return drawerSessionEndpoint
	}
	return "/embed-api/session"
}

func bearerHeader(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

func TestEmbedTicketRequiresDirectPreview(t *testing.T) {
	hn := newHarness(t)
	seedAppPreviewReview(t, hn, "run-emb-nodirect", "ap1")
	w := hn.do(http.MethodPost, "/api/runs/run-emb-nodirect/nodes/ap1/embed-ticket", nil)
	if w.Code != http.StatusConflict || errorCode(t, w.Body.Bytes()) != "direct_preview_unavailable" {
		t.Fatalf("want 409 without direct preview, got %d %s", w.Code, w.Body.String())
	}
	if w := hn.doWithCookie(http.MethodPost, "/api/runs/run-emb-nodirect/nodes/ap1/embed-ticket", nil, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("want 401 without session, got %d", w.Code)
	}
}

func TestEmbedSessionFlow(t *testing.T) {
	hn := newHarness(t)
	seedAppPreviewReview(t, hn, "run-emb", "ap1")
	seedAppPreviewReview(t, hn, "run-emb-other", "ap1")
	seedDirectPreview(t, hn, "run-emb", "ap1")
	fixedShareReviewTimeline(t, hn, "run-emb", "ap1")
	stamp := time.Date(2025, time.January, 2, 11, 0, 0, 0, time.UTC)
	if err := hn.db.Create(&models.Artifact{
		ID: "drawer-plan", RunID: "run-emb", NodeID: "ap1", Name: "plan.md", Kind: models.ArtifactKindMarkdown,
		Content: "# Plan", SizeBytes: 6, Revision: 1, CreatedAt: stamp, UpdatedAt: stamp,
	}).Error; err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	w := hn.do(http.MethodPost, "/api/runs/run-emb/nodes/ap1/embed-ticket", nil)
	issued := shareContractJSON(t, w, http.StatusOK)
	ticket := normalizeShareContractEmbedTicket(t, hn, issued, "run-emb", "ap1", models.EmbedKindSession, "", start)
	requireShareContract(t, "signed_in_drawer_ticket", issued)

	// Redemption must come from this origin with the custom header.
	if w := hn.doEmbed(http.MethodPost, drawerSessionEndpoint, map[string]any{"ticket": ticket},
		map[string]string{"Origin": "http://" + publicHost}); w.Code != http.StatusForbidden {
		t.Fatalf("missing header: %d", w.Code)
	}
	if w := hn.doEmbed(http.MethodPost, drawerSessionEndpoint, map[string]any{"ticket": ticket},
		map[string]string{"X-Grasp-Embed": "1", "Origin": "http://127.0.0.1:18080"}); w.Code != http.StatusForbidden {
		t.Fatalf("preview origin must not redeem: %d", w.Code)
	}
	if w := hn.doEmbed(http.MethodPost, drawerSessionEndpoint, map[string]any{"ticket": ticket},
		map[string]string{"X-Grasp-Embed": "1"}); w.Code != http.StatusForbidden {
		t.Fatalf("missing origin: %d", w.Code)
	}

	if w := hn.doEmbed(http.MethodPost, "/embed-api/session", map[string]any{"ticket": ticket}, redeemHeaders()); w.Code != http.StatusUnauthorized {
		t.Fatalf("private ticket accepted by shared redemption: %d", w.Code)
	}
	token := redeemShareContractTicket(t, hn, ticket, "run-emb", "ap1", models.EmbedKindSession, "", "signed_in_drawer_session")
	if w := hn.doEmbed(http.MethodPost, drawerSessionEndpoint, map[string]any{"ticket": ticket}, redeemHeaders()); w.Code != http.StatusUnauthorized {
		t.Fatalf("replay: %d", w.Code)
	}

	// The drawer credential still works when the public approval service is absent.
	claims, ok := hn.h.Embed.LookupSession(context.Background(), token)
	if !ok || claims.Username != "admin" {
		t.Fatal("drawer session must preserve the signed-in user")
	}
	headers := map[string]string{headerShareToken: token, gateshare.HeaderSilentPoll: "1"}
	public := shareContractPublic(t, hn, http.MethodGet, "/public/approvals/preview", nil, headers, http.StatusOK)
	if public["status"] != "invalid" {
		t.Fatalf("private session accepted by public approval: %+v", public)
	}
	start = time.Now()
	prev := shareContractPublic(t, hn, http.MethodGet, "/embed-api/drawer/preview", nil, headers, http.StatusOK)
	normalizeShareContractStatus(t, prev, claims.ExpiresAt, start)
	normalizeShareReviewDialogue(t, hn, "run-emb", "ap1", prev)
	requireShareContract(t, "review_active_preview", prev)
	if w := hn.doEmbed(http.MethodGet, "/api/runs/run-emb", nil, bearerHeader(token)); w.Code != http.StatusUnauthorized {
		t.Fatalf("api with drawer token: %d", w.Code)
	}
	dec := parseJSON(t, hn.doPublic(http.MethodPost, "/public/approvals/decide", map[string]any{
		"token": token, "action": "approve", "nonce": "x",
	}, map[string]string{headerShareRequest: "1", "Origin": "http://" + publicHost}))
	if dec["status"] != "invalid" {
		t.Fatalf("decide with drawer token: %+v", dec)
	}
	hn.h.ShareApprovals, hn.h.GateShareNonces = nil, nil
	arts := shareContractPublic(t, hn, http.MethodGet, "/embed-api/drawer/artifacts", nil, headers, http.StatusOK)
	requireShareContract(t, "signed_in_drawer_artifacts", arts)
	prev = shareContractPublic(t, hn, http.MethodGet, "/embed-api/drawer/preview", nil, map[string]string{headerShareToken: token, gateshare.HeaderIssueNonce: "1"}, http.StatusOK)
	if prev["status"] != "active" || prev["nonce"] != nil {
		t.Fatalf("first-party preview depends on approval: %+v", prev)
	}

	hn.db.Model(&models.Run{}).Where("id = ?", "run-emb").Update("status", "completed")
	after := parseJSON(t, hn.doPublic(http.MethodGet, "/embed-api/drawer/preview", nil, headers))
	if after["status"] == string(models.ShareLinkStateActive) {
		t.Fatalf("finished run still active: %+v", after)
	}
}

func TestEmbedChatPageFrameAncestors(t *testing.T) {
	hn := newHarness(t)
	seedAppPreviewReview(t, hn, "run-emb-page", "ap1")
	seedDirectPreview(t, hn, "run-emb-page", "ap1")

	for _, path := range []string{
		"/embed/runs/run-emb-page/nodes/ap1/chat",
		"/embed/runs/run-emb-page/nodes/ap1/shared-chat",
		"/embed/runs/run-emb-page/nodes/ap1/artifacts",
		"/embed/runs/run-emb-page/nodes/ap1/image",
		"/embed/runs/run-emb-page/nodes/ap1/demo",
	} {
		w := hn.doEmbed(http.MethodGet, path, nil, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s page: %d", path, w.Code)
		}
		if csp := w.Header().Get("Content-Security-Policy"); csp != "frame-ancestors http://127.0.0.1:18080 http://"+publicHost+":18080" {
			t.Fatalf("%s csp: %q", path, csp)
		}
		if w.Header().Get("X-Frame-Options") != "" {
			t.Fatalf("%s must not set X-Frame-Options", path)
		}
	}
	w := hn.doEmbed(http.MethodGet, "/embed/runs/run-emb-page/nodes/nope/chat", nil, nil)
	if csp := w.Header().Get("Content-Security-Policy"); csp != "frame-ancestors 'none'" {
		t.Fatalf("unknown node csp: %q", csp)
	}
}

func TestMCPEmbedOrigin(t *testing.T) {
	hn := newHarness(t)
	seedAppPreviewReview(t, hn, "run-emb-mcp", "ap1")
	seedDirectPreview(t, hn, "run-emb-mcp", "ap1")
	ticket := issueSessionTicket(t, hn, "run-emb-mcp", "ap1")
	tok := runToken(t, hn, "run-emb-mcp")

	path := "/mcp/runs/run-emb-mcp/embed-origin?nodeId=ap1&ticket=" + ticket
	if w := hn.doEmbed(http.MethodGet, path, nil, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("no run token: %d", w.Code)
	}
	w := hn.doEmbed(http.MethodGet, path, nil, bearerHeader(tok))
	if w.Code != http.StatusOK {
		t.Fatalf("origin: %d %s", w.Code, w.Body.String())
	}
	if got := parseJSON(t, w)["origin"]; got != "http://example.com" {
		t.Fatalf("origin=%v", got)
	}
	if w := hn.doEmbed(http.MethodGet, "/mcp/runs/run-emb-mcp/embed-origin?nodeId=other&ticket="+ticket, nil, bearerHeader(tok)); w.Code != http.StatusNotFound {
		t.Fatalf("wrong node: %d", w.Code)
	}
	// Peeking does not consume: the drawer can still redeem.
	redeem(t, hn, ticket)
	if w := hn.doEmbed(http.MethodGet, path, nil, bearerHeader(tok)); w.Code != http.StatusNotFound {
		t.Fatalf("consumed ticket still resolves: %d", w.Code)
	}
}

func TestEmbedTicketRecordsBrowserOrigin(t *testing.T) {
	hn := newHarness(t)
	seedAppPreviewReview(t, hn, "run-emb-origin", "ap1")
	seedDirectPreview(t, hn, "run-emb-origin", "ap1")
	req := httptest.NewRequest(http.MethodPost, "/api/runs/run-emb-origin/nodes/ap1/embed-ticket", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.AddCookie(&http.Cookie{Name: "cf_session", Value: hn.cookie})
	w := httptest.NewRecorder()
	hn.r.ServeHTTP(w, req)
	ticket, _ := parseJSON(t, w)["ticket"].(string)
	c, ok := hn.h.Embed.PeekTicket(context.Background(), ticket)
	if !ok || c.GraspOrigin != "http://localhost:5173" {
		t.Fatalf("peek ok=%v %+v", ok, c)
	}
}

func TestPublicEmbedTicketFlow(t *testing.T) {
	hn := newHarness(t)
	seedAppPreviewReview(t, hn, "run-emb-pub", "ap1")
	seedDirectPreview(t, hn, "run-emb-pub", "ap1")
	created := parseJSON(t, hn.do(http.MethodPost, "/api/runs/run-emb-pub/nodes/ap1/share-link", map[string]any{"permissionPreset": "full", "ttlTier": "24h"}))
	url, _ := created["url"].(string)
	share := strings.TrimPrefix(url[strings.Index(url, "#t="):], "#t=")

	pubHeaders := map[string]string{headerShareToken: share, headerShareRequest: "1", "Origin": "http://" + publicHost}
	res := parseJSON(t, hn.doPublic(http.MethodPost, "/public/approvals/embed-ticket", nil, pubHeaders))
	ticket, _ := res["ticket"].(string)
	if res["status"] != string(models.ShareLinkStateActive) || ticket == "" {
		t.Fatalf("public ticket: %+v", res)
	}
	if w := hn.doEmbed(http.MethodPost, drawerSessionEndpoint, map[string]string{"ticket": ticket}, redeemHeaders()); w.Code != http.StatusUnauthorized {
		t.Fatalf("public ticket accepted by signed-in drawer: %d", w.Code)
	}
	sess := redeem(t, hn, ticket)
	token, _ := sess["token"].(string)
	if sess["kind"] != string(models.EmbedKindShare) {
		t.Fatalf("kind: %+v", sess)
	}

	// Chat endpoints accept the drawer token in place of the share token.
	prev := parseJSON(t, hn.doPublic(http.MethodGet, "/public/approvals/preview", nil, map[string]string{headerShareToken: token}))
	if prev["status"] != string(models.ShareLinkStateActive) {
		t.Fatalf("preview with drawer token: %+v", prev)
	}
	private := parseJSON(t, hn.doPublic(http.MethodGet, "/embed-api/drawer/preview", nil, map[string]string{headerShareToken: token}))
	if private["status"] != "invalid" {
		t.Fatalf("public credential accepted by signed-in drawer: %+v", private)
	}
	// It can neither decide nor mint more credentials.
	dec := parseJSON(t, hn.doPublic(http.MethodPost, "/public/approvals/decide", map[string]any{
		"token": token, "action": "approve", "nonce": "x",
	}, map[string]string{headerShareRequest: "1", "Origin": "http://" + publicHost}))
	if dec["status"] != "invalid" {
		t.Fatalf("decide with drawer token: %+v", dec)
	}
	again := parseJSON(t, hn.doPublic(http.MethodPost, "/public/approvals/embed-ticket", nil, map[string]string{
		headerShareToken: token, headerShareRequest: "1", "Origin": "http://" + publicHost,
	}))
	if again["status"] != "invalid" {
		t.Fatalf("mint with drawer token: %+v", again)
	}
	if w := hn.doPublic(http.MethodPost, "/public/approvals/embed-ticket", nil, map[string]string{
		headerShareToken: share, headerShareRequest: "1", "Origin": "http://evil.test",
	}); w.Code != http.StatusForbidden {
		t.Fatalf("cross-site ticket request: %d", w.Code)
	}

	// Revoking the link cuts the drawer.
	if w := hn.do(http.MethodPost, "/api/runs/run-emb-pub/nodes/ap1/share-link/revoke", nil); w.Code != http.StatusOK {
		t.Fatalf("revoke: %d %s", w.Code, w.Body.String())
	}
	after := parseJSON(t, hn.doPublic(http.MethodGet, "/public/approvals/preview", nil, map[string]string{headerShareToken: token}))
	if after["status"] == string(models.ShareLinkStateActive) {
		t.Fatalf("drawer survived revoke: %+v", after)
	}
}

func TestDrawerEventsRequireOriginAndAcceptDrawerToken(t *testing.T) {
	hn := newHarness(t)
	seedAppPreviewReview(t, hn, "run-emb-ws", "ap1")
	seedDirectPreview(t, hn, "run-emb-ws", "ap1")
	token, _ := redeem(t, hn, issueSessionTicket(t, hn, "run-emb-ws", "ap1"))["token"].(string)

	srv := httptest.NewServer(hn.r)
	t.Cleanup(srv.Close)
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/embed-api/drawer/events"
	if socket, response, err := websocket.DefaultDialer.Dial(wsURL, nil); err == nil {
		socket.Close()
		t.Fatal("drawer socket accepted an upgrade without an origin")
	} else if response == nil || response.StatusCode != http.StatusForbidden {
		t.Fatalf("drawer socket origin check: %v", err)
	}
	origin := http.Header{"Origin": []string{srv.URL}}

	bad, _, err := websocket.DefaultDialer.Dial(wsURL, origin)
	if err != nil {
		t.Fatal(err)
	}
	_ = bad.WriteJSON(map[string]string{"token": "gse_" + strings.Repeat("0", 32)})
	var m map[string]any
	_ = bad.SetReadDeadline(time.Now().Add(5 * time.Second))
	if err := bad.ReadJSON(&m); err != nil || m["type"] != "error" {
		t.Fatalf("bad token frame: %v %+v", err, m)
	}
	bad.Close()

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, origin)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.WriteJSON(map[string]string{"token": token})
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	m = nil
	if err := conn.ReadJSON(&m); err != nil || m["type"] != "ready" {
		t.Fatalf("ready: %v %+v", err, m)
	}
}
