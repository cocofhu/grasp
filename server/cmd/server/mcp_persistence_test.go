package main

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/history"
	"github.com/cocofhu/grasp/internal/sandboxops"

	preview "github.com/cocofhu/grasp/internal/preview"
	previewtest "github.com/cocofhu/grasp/internal/preview/previewtest"
	sandboxapi "github.com/cocofhu/grasp/internal/sandbox/api"

	runmodule "github.com/cocofhu/grasp/internal/run"

	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"

	"github.com/cocofhu/grasp/internal/filestore"
	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type persistenceAgents map[string]agentapi.Agent

func (a persistenceAgents) Get(name string) (agentapi.Agent, bool) {
	agent, ok := a[name]
	return agent, ok
}

func persistenceDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "persistence.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := filestore.Attach(db, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.Run{}, &models.Sandbox{}, &models.SoloSession{}, &models.SoloMessage{}, &models.Artifact{}, &models.ArtifactVersion{}, &models.StateRun{}, &models.Gate{}); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

func TestSoloHistoryMCPRestoresScopeAndRevokesOldSandbox(t *testing.T) {
	db := persistenceDB(t)
	agents := persistenceAgents{"Solo": {Name: "Solo"}}
	sb := models.Sandbox{Name: "history-solo", RunID: "history-generation", ThreadID: "history-thread", Profile: "Solo", Purpose: models.SandboxPurposeSolo, Status: "running", Token: "history-token"}
	if err := db.Create(&sb).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.SoloSession{ID: sb.ThreadID, AgentName: sb.Profile, UserID: "alice", SandboxID: sb.ID, Status: models.SoloStatusRunning}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.SoloMessage{ID: "history-source", SessionID: sb.ThreadID, Role: "user", Content: "圆角19px，原始要求"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.SoloMessage{ID: "foreign-source", SessionID: "other-user-thread", Role: "user", Content: "other user's private task"}).Error; err != nil {
		t.Fatal(err)
	}
	preview := previewtest.New(db, nil, preview.Options{})
	preview.SetAgentsForTest(agents)
	host := mcp.NewHost(artifact.NewLegacyService(db))
	host.AddScopeSource(sandboxops.SoloScopeSource(db, agents))
	wireArtifactMCPPersistence(host, db, runmodule.New(db), preview)
	host.SetConversationHistoryProvider(history.New(db, func(runID string) (sandboxapi.PreviewBinding, bool) {
		row, _, _, ok := preview.SoloMCPBinding(runID)
		return row, ok
	}))
	request := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_history","arguments":{"view":"messages"}}}`)
	read := func(token string) (bool, string) {
		t.Helper()
		_, raw := host.ServeRPC(sb.RunID, token, request)
		var response struct {
			Result struct {
				IsError bool `json:"isError"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"result"`
		}
		if err := json.Unmarshal(raw, &response); err != nil || len(response.Result.Content) == 0 {
			t.Fatalf("MCP response: %s %v", raw, err)
		}
		return response.Result.IsError, response.Result.Content[0].Text
	}
	if failed, _ := read("wrong"); !failed {
		t.Fatal("wrong token read history")
	}
	if failed, text := read(sb.Token); failed || !strings.Contains(text, "圆角19px") || strings.Contains(text, "private task") {
		t.Fatalf("history scope: %v %s", failed, text)
	}
	// Even a token cached before the restart generation changes cannot select
	// the old namespace once the session points at a replacement sandbox.
	if err := db.Model(&models.SoloSession{}).Where("id = ?", sb.ThreadID).Update("sandbox_id", sb.ID+1).Error; err != nil {
		t.Fatal(err)
	}
	if failed, _ := read(sb.Token); !failed {
		t.Fatal("replaced sandbox retained history access")
	}
}

func TestArtifactMCPPersistenceRestoresSoloAfterRestart(t *testing.T) {
	for _, scenario := range []string{"running", "wrong token", "closed", "replaced sandbox", "missing agent", "no capabilities", "database error"} {
		t.Run(scenario, func(t *testing.T) {
			db := persistenceDB(t)
			caps := &models.AgentCapabilities{Interaction: models.InteractionAuto, Tools: []string{models.ToolSetPreview}}
			agents := persistenceAgents{"Solo": {Name: "Solo", Capabilities: caps, Language: "zh-CN"}}
			sb := models.Sandbox{Name: "solo-sandbox", RunID: "solo-session-generation", ThreadID: "session", Profile: "Solo", Purpose: models.SandboxPurposeSolo, Status: "running", Token: "persisted-solo-token"}
			if err := db.Create(&sb).Error; err != nil {
				t.Fatal(err)
			}
			session := models.SoloSession{ID: "session", AgentName: "Solo", SandboxID: sb.ID, Status: models.SoloStatusRunning}
			wantLanguage := lang.ZH
			switch scenario {
			case "running":
				session.AgentLanguage = "en"
				wantLanguage = lang.EN
			case "closed":
				session.Status = models.SoloStatusClosed
			case "replaced sandbox":
				session.SandboxID++
			case "missing agent":
				delete(agents, "Solo")
			case "no capabilities":
				agents["Solo"] = agentapi.Agent{Name: "Solo"}
			}
			if err := db.Create(&session).Error; err != nil {
				t.Fatal(err)
			}
			if scenario == "database error" {
				if err := db.Migrator().DropTable(&models.SoloSession{}); err != nil {
					t.Fatal(err)
				}
			}
			preview := previewtest.New(db, nil, preview.Options{})
			preview.SetAgentsForTest(agents)
			// A fresh host has no in-memory state for the namespace.
			host := mcp.NewHost(artifact.NewLegacyService(db))
			host.AddScopeSource(sandboxops.SoloScopeSource(db, agents))
			wireArtifactMCPPersistence(host, db, runmodule.New(db), preview)
			token := sb.Token
			if scenario == "wrong token" {
				token = "unrelated-token"
			}
			_, err := host.WriteArtifact(sb.RunID, token, "solo", "notes.txt", "restored", "text")
			authorized := scenario == "running" || scenario == "no capabilities"
			if !authorized {
				if !errors.Is(err, mcp.ErrUnauthorized) {
					t.Fatalf("invalid Solo binding authorized: %v", err)
				}
				if scenario != "wrong token" && (host.ActiveNode(sb.RunID) != "mcp" || host.ActiveCaps(sb.RunID) != nil) {
					t.Fatal("invalid Solo binding restored capabilities")
				}
				return
			}
			if err != nil {
				t.Fatalf("persisted Solo token failed after restart: %v", err)
			}
			if node := host.ActiveNode(sb.RunID); node != "solo" {
				t.Fatalf("active node = %q", node)
			}
			if canPreview := host.ActiveCaps(sb.RunID).CanPreview(); canPreview != (scenario == "running") {
				t.Fatalf("restored preview permission = %v", canPreview)
			}
			if got := host.ActiveLanguage(sb.RunID); got != wantLanguage {
				t.Fatalf("restored Solo language = %q, want %q", got, wantLanguage)
			}
			if err := db.Model(&session).Update("status", models.SoloStatusClosed).Error; err != nil {
				t.Fatal(err)
			}
			// Closing the session ends the scope; teardown then releases the
			// host's state for it.
			host.ReleaseRun(sb.RunID, "test")
			if _, err := host.WriteArtifact(sb.RunID, token, "solo", "notes.txt", "after close", "text"); !errors.Is(err, mcp.ErrUnauthorized) {
				t.Fatalf("closed Solo binding remained authorized: %v", err)
			}
			if host.ActiveNode(sb.RunID) != "mcp" || host.ActiveCaps(sb.RunID) != nil {
				t.Fatal("closed Solo binding restored revoked capabilities")
			}
			if got := host.ActiveLanguage(sb.RunID); got != lang.ZH {
				t.Fatalf("closed Solo retained %q after release", got)
			}
		})
	}
}

// Resolve workflow capabilities from the stored visit, even between turns and
// when the resident still identifies the previous Agent.
func TestArtifactMCPPersistenceResolvesWorkflowNode(t *testing.T) {
	for _, waiting := range []bool{false, true} {
		t.Run(map[bool]string{false: "workflow", true: "waiting for a reply"}[waiting], func(t *testing.T) {
			db := persistenceDB(t)
			caps := &models.AgentCapabilities{Interaction: models.InteractionAuto}
			run := models.Run{ID: "workflow-run", ExecutionVersion: models.RunExecutionSession, SessionFlow: &models.RunSessionFlow{NodeID: "node"}, Status: "running", McpToken: "workflow-token", Graph: models.Graph{Nodes: []models.Node{{ID: "node", Type: "agent", Caps: caps}}}}
			wantLanguage := lang.ZH
			if waiting {
				run.Graph.Nodes[0].Language = "en"
				caps.Interaction = models.InteractionClarify
				wantLanguage = lang.EN
			}
			if err := db.Create(&run).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Create(&models.Sandbox{Name: "retained-workflow", RunID: run.ID, NodeID: "previous", Purpose: models.SandboxPurposeSolo, Status: "running"}).Error; err != nil {
				t.Fatal(err)
			}
			if waiting {
				if err := db.Create(&models.StateRun{RunID: run.ID, NodeID: "node", Status: "waiting_human", Mode: "manual"}).Error; err != nil {
					t.Fatal(err)
				}
			}
			host := mcp.NewHost(artifact.NewLegacyService(db))
			wireArtifactMCPPersistence(host, db, runmodule.New(db), previewtest.New(db, nil, preview.Options{}))
			if got := host.ActiveLanguage(run.ID); got != wantLanguage {
				t.Fatalf("restored workflow language = %q, want %q", got, wantLanguage)
			}
			if node := host.ActiveNode(run.ID); node != "node" {
				t.Fatalf("workflow node = %q", node)
			}
			if interactive := host.ActiveCaps(run.ID).Clarify(); interactive != waiting {
				t.Fatalf("interactive = %v, want %v", interactive, waiting)
			}
		})
	}
}
