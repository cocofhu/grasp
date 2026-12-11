package handlers_test

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"

	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/share"
	gateshare "github.com/cocofhu/grasp/internal/share/presentation"
	"github.com/cocofhu/grasp/internal/share/sharetest"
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

func shareContractPublic(t *testing.T, hn *harness, method, path string, body any, headers map[string]string, status int) map[string]any {
	t.Helper()
	w := hn.doPublic(method, path, body, headers)
	for key, want := range map[string]string{
		"Cache-Control": "no-store", "X-Frame-Options": "DENY", "Referrer-Policy": "no-referrer",
		"X-Content-Type-Options": "nosniff", "Access-Control-Allow-Origin": "",
	} {
		if got := w.Header().Get(key); got != want {
			t.Fatalf("%s %s %s=%q, want %q", method, path, key, got, want)
		}
	}
	return shareContractJSON(t, w, status)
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

type shareContractLink struct {
	token     string
	expiresAt time.Time
}

func normalizeShareContractCreate(t *testing.T, hn *harness, body map[string]any, runID, nodeID, path string, kind models.ShareLinkKind, ttl time.Duration, start time.Time) shareContractLink {
	t.Helper()
	raw, _ := body["url"].(string)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.Host != "example.com" || u.Path != path || u.RawQuery != "" {
		t.Fatalf("share URL does not match the published origin/path: %v (%v)", u, err)
	}
	token, ok := strings.CutPrefix(u.Fragment, "t=")
	if !ok || !gateshare.ValidTokenShape(token) {
		t.Fatal("share URL has no valid fragment credential")
	}
	var link sharetest.Link
	if err := sharetest.TakeLink(hn.db.Where("token_hash = ?", gateshare.HashToken(token)), &link); err != nil {
		t.Fatal(err)
	}
	if matched, _ := regexp.MatchString(`^gsl-[0-9a-f]{8}-[0-9a-f]{3}$`, link.ID); !matched || body["id"] != link.ID ||
		link.RunID != runID || link.NodeID != nodeID || link.Kind != kind || link.CreatedBy != "admin" {
		t.Fatalf("persisted link ID=%q run=%q node=%q kind=%q creator=%q", link.ID, link.RunID, link.NodeID, link.Kind, link.CreatedBy)
	}
	shareContractExpiry(t, body, link.ExpiresAt, start.Add(ttl), time.Now().Add(ttl))
	body["id"] = "<persisted-share-id>"
	body["url"] = "http://example.com" + path + "#t=<share-token>"
	return shareContractLink{token: token, expiresAt: link.ExpiresAt}
}

func normalizeShareContractStatus(t *testing.T, body map[string]any, expiry, start time.Time) {
	t.Helper()
	actual, ok := body["remainingSec"].(float64)
	min, max := time.Until(expiry).Seconds()-1, expiry.Sub(start).Seconds()+1
	if !ok || actual < min || actual > max || actual != float64(int64(actual)) {
		t.Fatalf("remainingSec=%v, want integer in [%f,%f]", body["remainingSec"], min, max)
	}
	shareContractExpiry(t, body, expiry, expiry, expiry)
	body["remainingSec"] = float64(0)
}

func fixedShareReviewTimeline(t *testing.T, hn *harness, runID, nodeID string) {
	t.Helper()
	var conversation models.ReactConversation
	if err := hn.db.Where("run_id = ? AND node_id = ?", runID, nodeID).Take(&conversation).Error; err != nil {
		t.Fatal(err)
	}
	for i := range conversation.Messages {
		conversation.Messages[i].At = "2025-01-02T11:00:00Z"
	}
	if err := hn.db.Select("Messages").Updates(&conversation).Error; err != nil {
		t.Fatal(err)
	}
}

func normalizeShareReviewDialogue(t *testing.T, hn *harness, runID, nodeID string, body map[string]any) {
	t.Helper()
	dialogue, ok := body["dialogue"].(map[string]any)
	state, found := hn.engine().PublicDialogueSnapshot(runID, nodeID)
	if !ok || !found || state.Epoch <= 0 || state.Seq == 0 || dialogue["epoch"] != float64(state.Epoch) ||
		dialogue["seq"] != float64(state.Seq) {
		t.Fatalf("preview dialogue version does not match the public node state: epoch=%v seq=%v, published %d/%d",
			dialogue["epoch"], dialogue["seq"], state.Epoch, state.Seq)
	}
	rows, ok := dialogue["rows"].([]any)
	if !ok || len(rows) != 1 || len(state.Rows) != 1 {
		t.Fatalf("preview and public node state must each contain the seeded row: %v / %v", dialogue["rows"], state.Rows)
	}
	row, ok := rows[0].(map[string]any)
	if !ok || state.Rows[0].Rev == 0 || row["id"] != state.Rows[0].ID || row["rev"] != float64(state.Rows[0].Rev) {
		t.Fatalf("preview row revision does not match the published row: %v / %+v", row, state.Rows[0])
	}
	// Engine boots and asynchronous publications can stamp different versions
	// on this same conversation. Keep the numeric wire types in the fixture.
	dialogue["epoch"] = float64(1)
	dialogue["seq"] = float64(1)
	row["rev"] = float64(1)
}

func TestShareManagementHTTPContracts(t *testing.T) {
	for _, tc := range []struct {
		name, preset, tier string
		kind               models.ShareLinkKind
		ttl                time.Duration
	}{
		{"gate", "react_only", "8h", models.ShareLinkKindHumanGate, 8 * time.Hour},
		{"review", "full", "24h", models.ShareLinkKindReview, 24 * time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hn := newHarness(t)
			runID, nodeID := "contract-"+tc.name, "share-node"
			if tc.kind == models.ShareLinkKindHumanGate {
				seedHumanGate(t, hn, runID, nodeID, nil)
			} else {
				seedAppPreviewReview(t, hn, runID, nodeID)
				fixedShareReviewTimeline(t, hn, runID, nodeID)
				seedDirectPreview(t, hn, runID, nodeID)
			}
			path := "/api/runs/" + runID + "/nodes/" + nodeID + "/share-link"
			requireShareContract(t, "management_session_required", shareContractJSON(t, hn.doWithCookie(http.MethodPost, path, nil, ""), http.StatusUnauthorized))
			start := time.Now()
			created := shareContractJSON(t, hn.do(http.MethodPost, path, map[string]string{"permissionPreset": tc.preset, "ttlTier": tc.tier}), http.StatusOK)
			link := normalizeShareContractCreate(t, hn, created, runID, nodeID, "/public/approvals", tc.kind, tc.ttl, start)
			requireShareContract(t, tc.name+"_create", created)
			token := link.token

			start = time.Now()
			status := shareContractJSON(t, hn.do(http.MethodGet, path, nil), http.StatusOK)
			normalizeShareContractStatus(t, status, link.expiresAt, start)
			requireShareContract(t, tc.name+"_management_status", status)

			silent := map[string]string{headerShareToken: token, gateshare.HeaderSilentPoll: "1"}
			start = time.Now()
			active := shareContractPublic(t, hn, http.MethodGet, "/public/approvals/preview", nil, silent, http.StatusOK)
			normalizeShareContractStatus(t, active, link.expiresAt, start)
			if tc.kind == models.ShareLinkKindReview {
				normalizeShareReviewDialogue(t, hn, runID, nodeID, active)
			}
			requireShareContract(t, tc.name+"_active_preview", active)

			writeHeaders := map[string]string{headerShareToken: token, headerShareRequest: "1", "Origin": "http://" + publicHost}
			if tc.kind == models.ShareLinkKindHumanGate {
				assertGateSharePreview(t, hn, link, token, active, writeHeaders)
			} else {
				assertReviewShareDrawer(t, hn, runID, nodeID, token, writeHeaders)
			}

			start = time.Now()
			reissued := shareContractJSON(t, hn.do(http.MethodPost, path+"/regen", nil), http.StatusOK)
			next := normalizeShareContractCreate(t, hn, reissued, runID, nodeID, "/public/approvals", tc.kind, tc.ttl, start)
			if next.token == token {
				t.Fatal("regenerate returned the original share credential")
			}
			requireShareContract(t, tc.name+"_create", reissued)
			inactive := shareContractPublic(t, hn, http.MethodGet, "/public/approvals/preview", nil, silent, http.StatusOK)
			requireShareContract(t, tc.name+"_revoked_preview", inactive)
			invalid := shareContractPublic(t, hn, http.MethodGet, "/public/approvals/preview", nil, nil, http.StatusOK)
			requireShareContract(t, "public_invalid", invalid)
			requireShareContract(t, "management_revoked", shareContractJSON(t, hn.do(http.MethodPost, path+"/revoke", nil), http.StatusOK))
		})
	}
}

func assertGateSharePreview(t *testing.T, hn *harness, link shareContractLink, token string, active map[string]any, writeHeaders map[string]string) {
	t.Helper()
	visualHash, visualOK := active["visualHtmlHash"].(string)
	upstreamHash, upstreamOK := active["upstreamHash"].(string)
	if !visualOK || !upstreamOK || visualHash == "" || upstreamHash == "" {
		t.Fatal("full preview is missing the hashes needed for sparse polling")
	}
	start := time.Now()
	sparse := shareContractPublic(t, hn, http.MethodGet, "/public/approvals/preview", nil, map[string]string{
		headerShareToken: token, gateshare.HeaderSilentPoll: "1",
		gateshare.HeaderKnownVisualHTMLHash: visualHash,
		gateshare.HeaderKnownUpstreamHash:   upstreamHash,
	}, http.StatusOK)
	normalizeShareContractStatus(t, sparse, link.expiresAt, start)
	requireShareContract(t, "gate_sparse_preview", sparse)

	start = time.Now()
	withNonce := shareContractPublic(t, hn, http.MethodGet, "/public/approvals/preview", nil, map[string]string{headerShareToken: token, gateshare.HeaderSilentPoll: "1", gateshare.HeaderIssueNonce: "1"}, http.StatusOK)
	nonce, _ := withNonce["nonce"].(string)
	decoded, err := hex.DecodeString(nonce)
	if err != nil || len(decoded) != 16 {
		t.Fatal("preview response did not issue a 16-byte nonce")
	}
	var record sharetest.Nonce
	check := hn.db.Where("token_hash = ? AND nonce = ?", gateshare.HashToken(token), nonce)
	if err := sharetest.TakeNonce(check, &record); err != nil || record.ExpiresAt.Before(start.Add(15*time.Minute)) || record.ExpiresAt.After(time.Now().Add(15*time.Minute)) {
		t.Fatalf("issued nonce has incorrect persistence or lifetime: %v", err)
	}
	normalizeShareContractStatus(t, withNonce, link.expiresAt, start)
	withNonce["nonce"] = "<persisted-nonce>"
	requireShareContract(t, "gate_preview_with_nonce", withNonce)
	blocked := shareContractPublic(t, hn, http.MethodPost, "/public/approvals/decide",
		map[string]string{"token": token, "nonce": nonce, "action": "approve", "name": "Reviewer", "comment": "Looks good"}, writeHeaders, http.StatusForbidden)
	requireShareContract(t, "gate_react_only_decision_denied", blocked)
	if err := sharetest.TakeNonce(check, &record); err != nil {
		t.Fatalf("denied decision consumed the nonce: %v", err)
	}
}

func assertReviewShareDrawer(t *testing.T, hn *harness, runID, nodeID, token string, writeHeaders map[string]string) {
	t.Helper()
	start := time.Now()
	ticket := shareContractPublic(t, hn, http.MethodPost, "/public/approvals/embed-ticket", nil, writeHeaders, http.StatusOK)
	rawTicket := normalizeShareContractEmbedTicket(t, hn, ticket, runID, nodeID, models.EmbedKindShare, gateshare.HashToken(token), start)
	requireShareContract(t, "review_drawer_ticket", ticket)
	drawer := redeemShareContractTicket(t, hn, rawTicket, runID, nodeID, models.EmbedKindShare, gateshare.HashToken(token), "review_drawer_session")
	disallowed := shareContractPublic(t, hn, http.MethodPost, "/public/approvals/embed-ticket", nil, map[string]string{
		headerShareToken: drawer, headerShareRequest: "1", "Origin": "http://" + publicHost,
	}, http.StatusOK)
	requireShareContract(t, "public_invalid", disallowed)
}

func normalizeShareContractEmbedTicket(t *testing.T, hn *harness, body map[string]any, runID, nodeID string, kind models.EmbedKind, linkHash string, start time.Time) string {
	t.Helper()
	ticket, _ := body["ticket"].(string)
	if !share.ValidEmbedTicketShape(ticket) || body["runId"] != runID || body["nodeId"] != nodeID {
		t.Fatal("ticket does not match the expected response scope")
	}
	claims, ok := hn.h.Embed.PeekTicket(context.Background(), ticket)
	if !ok || models.EmbedKind(claims.Kind) != kind || claims.RunID != runID || claims.NodeID != nodeID || claims.ShareTokenHash != linkHash {
		t.Fatal("ticket does not match the persisted claims")
	}
	shareContractExpiry(t, body, claims.ExpiresAt, start.Add(share.EmbedTicketTTL), time.Now().Add(share.EmbedTicketTTL))
	if kind == models.EmbedKindSolo && claims.Username != "admin" {
		t.Fatal("Solo ticket is not bound to the session owner")
	}
	body["ticket"] = "<persisted-ticket>"
	return ticket
}

func redeemShareContractTicket(t *testing.T, hn *harness, ticket, runID, nodeID string, kind models.EmbedKind, linkHash, sample string) string {
	t.Helper()
	request := map[string]string{"ticket": ticket}
	start := time.Now()
	w := hn.doEmbed(http.MethodPost, embedRedemptionEndpoint(ticket), request, redeemHeaders())
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("embed session cache headers: %v", w.Header())
	}
	body := shareContractJSON(t, w, http.StatusOK)
	token, _ := body["token"].(string)
	if !share.IsEmbedSessionToken(token) || body["kind"] != string(kind) || body["runId"] != runID || body["nodeId"] != nodeID {
		t.Fatal("redeemed session does not match expected response scope")
	}
	claims, ok := hn.h.Embed.LookupSession(context.Background(), token)
	if !ok || models.EmbedKind(claims.Kind) != kind || claims.RunID != runID || claims.NodeID != nodeID || claims.ShareTokenHash != linkHash {
		t.Fatal("redeemed session does not match the persisted claims")
	}
	ttl := share.EmbedSessionTTL
	if kind == models.EmbedKindSession {
		ttl = share.DrawerSessionTTL
	}
	shareContractExpiry(t, body, claims.ExpiresAt, start.Add(ttl), time.Now().Add(ttl))
	if kind == models.EmbedKindSolo && claims.Username != "admin" {
		t.Fatal("Solo embed session is not bound to the session owner")
	}
	body["token"] = "<persisted-session-token>"
	requireShareContract(t, sample, body)
	return token
}

func TestAppShareAndSoloEmbedHTTPContracts(t *testing.T) {
	hn := newHarness(t)
	hn.h.Solo = solosession.NewSoloService(hn.db, hn.sandboxService(), hn.h.Agents, nil)
	preview := newPreviewFixture(hn.db, hn.mgr)
	preview.SetAgentsForTest(hn.h.Agents)
	hn.h.Preview = preview
	hn.host.SetPreviewStore(preview)
	hn.host.SetPreviewSandboxOps(preview)
	const runID, nodeID, sessionID = "contract-solo-run", "solo", "contract-solo-session"
	sb := models.Sandbox{
		Name: "contract-share-box", RunID: runID, ThreadID: sessionID, Purpose: models.SandboxPurposeSolo,
		Profile: "share-agent", Status: models.SandboxStatusRunning,
	}
	if err := hn.db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	if err := hn.db.Create(&models.SoloSession{ID: sessionID, UserID: "admin", AgentName: sb.Profile, SandboxID: sb.ID, Status: models.SoloStatusRunning}).Error; err != nil {
		t.Fatal(err)
	}
	if err := hn.h.Agents.Save(agentapi.Agent{Name: sb.Profile, AcpBackend: clicatalog.BackendCursor, Capabilities: testPreviewCaps}); err != nil {
		t.Fatal(err)
	}
	if err := preview.ReplacePreview(mcp.PreviewPort{
		RunID: runID, NodeID: nodeID, Port: 18080, Label: "Direct", Host: strings.TrimRight(embedDirectURL, "/"),
		SandboxName: sb.Name, Healthy: true, Mode: mcp.PreviewModeDirect, DirectURL: embedDirectURL,
	}); err != nil {
		t.Fatal(err)
	}

	manage := "/api/solo/sessions/" + sessionID
	start := time.Now()
	w := hn.do(http.MethodPost, manage+"/embed-ticket", nil)
	body := shareContractJSON(t, w, http.StatusOK)
	soloTicket := normalizeShareContractEmbedTicket(t, hn, body, runID, nodeID, models.EmbedKindSolo, "", start)
	requireShareContract(t, "solo_embed_ticket", body)
	request := map[string]string{"ticket": soloTicket}
	denied := hn.doEmbed(http.MethodPost, "/embed-api/session", request, map[string]string{"Origin": "http://" + publicHost})
	requireShareContract(t, "embed_csrf", shareContractJSON(t, denied, http.StatusForbidden))
	redeemShareContractTicket(t, hn, soloTicket, runID, nodeID, models.EmbedKindSolo, "", "solo_embed_session")
	replayed := hn.doEmbed(http.MethodPost, "/embed-api/session", request, redeemHeaders())
	if replayed.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("ticket replay cache headers: %v", replayed.Header())
	}
	requireShareContract(t, "embed_ticket_invalid", shareContractJSON(t, replayed, http.StatusUnauthorized))

	opts := map[string]any{"port": 18080, "chatMode": models.PreviewChatIsolated}
	start = time.Now()
	app := shareContractJSON(t, hn.do(http.MethodPost, manage+"/preview-share", opts), http.StatusOK)
	link := normalizeShareContractCreate(t, hn, app, runID, nodeID, "/public/approvals/app", models.ShareLinkKindAppPreview, 24*time.Hour, start)
	requireShareContract(t, "app_preview_created", app)
	hash := gateshare.HashToken(link.token)
	headers := map[string]string{headerShareToken: link.token, headerShareRequest: "1", "Origin": "http://" + publicHost}
	start = time.Now()
	open := shareContractPublic(t, hn, http.MethodPost, "/public/approvals/app/open", nil, headers, http.StatusOK)
	appTicket := normalizeShareContractEmbedTicket(t, hn, open, runID, nodeID, models.EmbedKindAppPreview, hash, start)
	requireShareContract(t, "app_preview_open", open)
	embedToken := redeemShareContractTicket(t, hn, appTicket, runID, nodeID, models.EmbedKindAppPreview, hash, "app_preview_embed_session")

	headers[headerShareToken] = embedToken
	current := shareContractPublic(t, hn, http.MethodPost, "/public/approvals/app/session", map[string]string{}, headers, http.StatusOK)
	previewTicket, _ := current["ticket"].(string)
	claims, ok := hn.h.GateShareTickets.Lookup(context.Background(), previewTicket)
	if !ok || claims.TokenHash != hash || claims.RunID != runID || claims.NodeID != nodeID || claims.Port != 18080 || models.PreviewTicketPurpose(claims.Purpose) != models.PreviewPurposeAPI ||
		current["iframePath"] != "/public/approvals/preview-api/"+previewTicket+"/" {
		t.Fatal("preview session ticket is not bound to the expected app")
	}
	current["ticket"] = "<persisted-preview-ticket>"
	current["iframePath"] = "/public/approvals/preview-api/<persisted-preview-ticket>/"
	requireShareContract(t, "app_preview_session", current)
	private := shareContractPublic(t, hn, http.MethodGet, "/public/approvals/app/main-chat", nil, headers, http.StatusForbidden)
	requireShareContract(t, "app_preview_main_chat_private", private)
	requireShareContract(t, "app_preview_revoked", shareContractJSON(t, hn.do(http.MethodDelete, manage+"/preview-share", opts), http.StatusOK))
	headers[headerShareToken] = link.token
	requireShareContract(t, "app_preview_inactive", shareContractPublic(t, hn, http.MethodPost, "/public/approvals/app/open", nil, headers, http.StatusGone))
}
