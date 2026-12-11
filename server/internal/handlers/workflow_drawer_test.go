package handlers_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/clicatalog"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
)

func TestWorkflowDrawerBindsTheOwnerAndAuditsTheOperator(t *testing.T) {
	hn := newHarness(t)
	hn.h.Solo = solosession.NewSoloService(hn.db, hn.sandboxService(), hn.h.Agents, nil)
	hn.h.ShareApprovals, hn.h.GateShareNonces = nil, nil
	preview := newPreviewFixture(hn.db, hn.mgr)
	preview.SetAgentsForTest(hn.h.Agents)
	hn.h.Preview = preview
	hn.host.SetPreviewStore(preview)
	hn.host.SetPreviewSandboxOps(preview)
	const runID, sessionID, owner = "run-workflow-drawer", "workflow-drawer-session", "admin"
	const agent = "workflow-drawer-agent"
	caps := &models.AgentCapabilities{Interaction: models.InteractionClarify, Tools: []string{models.ToolAskQuestion, models.ToolSetPreview}}
	if err := hn.h.Agents.Save(agentapi.Agent{Name: agent, AcpBackend: clicatalog.BackendCursor, Capabilities: caps}); err != nil {
		t.Fatal(err)
	}
	resident := models.Sandbox{Name: "workflow-drawer-resident", Purpose: models.SandboxPurposeSolo, ThreadID: sessionID, RunID: runID, Profile: agent, Status: "running"}
	run := models.Run{
		ID: runID, ExecutionVersion: models.RunExecutionSession, SessionID: sessionID, Status: models.RunStatusWaitingHuman,
		SessionFlow: &models.RunSessionFlow{Owner: owner, NodeID: "clarify", AgentReady: true},
	}
	if err := hn.db.Create(&resident).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{
		&run,
		&models.SoloSession{ID: sessionID, UserID: owner, RunID: &run.ID, AgentName: agent, SandboxID: resident.ID, Status: models.SoloStatusRunning},
		&models.SoloMessage{ID: "drawer-history", SessionID: sessionID, Role: "user", Content: "existing workflow history"},
	} {
		if err := hn.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	hn.h.WorkflowSessionLink = func(id string) (models.Run, string, error) {
		return run, owner, nil
	}
	if err := preview.ReplacePreview(mcp.PreviewPort{
		RunID: runID, NodeID: models.SoloNodeID, Port: 18080, SandboxName: resident.Name,
		Host: strings.TrimRight(embedDirectURL, "/"), Healthy: true,
	}); err != nil {
		t.Fatal(err)
	}
	viewer := workflowMemberCookie(t, hn, "drawer-viewer", false)
	operator := workflowMemberCookie(t, hn, "drawer-operator", true)
	ticketPath := "/api/solo/sessions/" + sessionID + "/embed-ticket"
	if w := hn.doWithCookie(http.MethodPost, ticketPath, nil, viewer); w.Code != http.StatusForbidden {
		t.Fatalf("read-only member could issue a drawer ticket: %d", w.Code)
	}
	w := hn.doWithCookie(http.MethodPost, ticketPath, nil, operator)
	if w.Code != http.StatusOK {
		t.Fatalf("operator ticket: %d %s", w.Code, w.Body)
	}
	ticket := parseJSON(t, w)["ticket"].(string)
	claims, ok := hn.h.Embed.PeekTicket(t.Context(), ticket)
	if !ok || claims.Username != "drawer-operator" {
		t.Fatal("ticket does not identify the real operator")
	}
	token := redeem(t, hn, ticket)["token"].(string)
	base := "/embed-api/solo/" + runID
	headers := bearerHeader(token)
	if w := hn.doEmbed(http.MethodGet, base+"/messages", nil, headers); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "existing workflow history") {
		t.Fatalf("operator cannot read the bound session: %d %s", w.Code, w.Body)
	}
	headers["Idempotency-Key"] = "invalid"
	if w := hn.doEmbed(http.MethodPost, base+"/turns", map[string]string{"text": "preview note"}, headers); w.Code != http.StatusBadRequest || errorCode(t, w.Body.Bytes()) != "client_message_id_invalid" {
		t.Fatalf("embedded turn bypassed the workflow turn contract: %d %s", w.Code, w.Body)
	}
	if w := hn.doEmbed(http.MethodPut, base+"/queue", map[string][]string{"ids": {}}, headers); w.Code != http.StatusOK {
		t.Fatalf("operator queue action: %d %s", w.Code, w.Body)
	}
	var audits []models.AuditEvent
	if err := hn.db.Where("run_id = ? AND action = ? AND actor = ?", runID, models.AuditActionRunSession, "drawer-operator").Find(&audits).Error; err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(audits, func(audit models.AuditEvent) bool {
		return audit.Payload["operation"] == "PUT /embed-api/solo/:runId/queue"
	}) {
		t.Fatalf("missing embedded action audit: %+v", audits)
	}
}
