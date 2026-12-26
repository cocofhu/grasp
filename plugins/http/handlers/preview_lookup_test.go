package handlers

import (
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview"
	"github.com/cocofhu/grasp/plugins/agent-loop/preview/previewtest"
	"github.com/cocofhu/grasp/plugins/agent/catalog/agentcatalogtest"
	mcp "github.com/cocofhu/grasp/plugins/mcp/host"
	"github.com/cocofhu/grasp/plugins/mcp/host/mcptest"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway"
	"github.com/cocofhu/grasp/plugins/sandbox/gateway/sandboxtest"
	"github.com/cocofhu/grasp/plugins/sandbox/manager/resident"
	sandboxschema "github.com/cocofhu/grasp/plugins/sandbox/records/schema"
	"github.com/cocofhu/grasp/plugins/usage/ledgertest"
)

func TestLookupPreviewRegistration(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := databasetest.OpenSQLiteTest(t.TempDir() + "/p.db")
	if err != nil {
		t.Fatal(err)
	}
	fg := sandboxtest.New(t)
	fg.Seed(sandboxtest.LocalID("sb1"))
	fg.SetEndpoints(sandboxtest.LocalID("sb1"), map[string]string{
		"session": "10.0.0.5:34567",
		"3000":    "10.0.0.5:3000",
	})
	mgr := gateway.NewManager(fg.Client(), gateway.ManagerOptions{InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace"})
	skills := agentcatalogtest.New(t.TempDir())
	hostMCP := mcptest.NewHost()
	sbx := resident.New(sandboxtest.ResidentStores(db), mgr, skills, hostMCP, resident.Options{Max: 2, IdleTTL: time.Minute}, ledgertest.Writer(db))
	preview := previewtest.New(db, mgr, preview.Options{})
	hostMCP.SetPreviewStore(preview)

	_ = preview.ReplacePreview(t.Context(), mcp.PreviewPort{
		SessionID: "r1", Port: 3000, Label: "web",
		SandboxName: sandboxtest.LocalID("sb1"), Healthy: true,
		RegisteredAt: time.Now(),
	})
	_ = db.Create(&sandboxschema.Sandbox{
		Name: sandboxtest.LocalID("sb1"), Status: "running",
	}).Error

	h := &Handlers{MCP: hostMCP, Preview: preview, Sbx: sbx}
	if reg := h.lookupPreviewRegistration("r1", 3000); reg.RegistrationID == 0 || reg.SandboxName != sandboxtest.LocalID("sb1") {
		t.Fatalf("lookup = %+v", reg)
	}

	if reg := h.lookupPreviewRegistration("r1", 3001); reg.SandboxName != "" || reg.RegistrationID != 0 {
		t.Fatalf("unregistered port resolved to %+v", reg)
	}
}
