package resident

import (
	"testing"
	"time"

	"github.com/cocofhu/grasp/internal/agentcatalog/agentcatalogtest"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/artifact"
	"github.com/cocofhu/grasp/internal/mcp"
	"github.com/cocofhu/grasp/internal/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/internal/modelrouting"
	"github.com/cocofhu/grasp/internal/project"
	"github.com/cocofhu/grasp/internal/runtime"
	sandbox "github.com/cocofhu/grasp/internal/sandboxgw"
	"github.com/cocofhu/grasp/internal/sandboxgw/sandboxtest"
	solosession "github.com/cocofhu/grasp/internal/soloflow/session"
	"github.com/cocofhu/grasp/internal/tokenledger/ledgertest"
	"gorm.io/gorm"
)

func newSoloFixture(t *testing.T, acpPort, maxSolo int) (*solosession.SoloService, *SandboxService, *sandboxtest.FakeGateway, *gorm.DB) {
	t.Helper()
	solo, sbx, fg, db, _ := newSoloFixtureWithHost(t, acpPort, maxSolo)
	return solo, sbx, fg, db
}

func newSoloFixtureWithHost(t *testing.T, acpPort, maxSolo int) (*solosession.SoloService, *SandboxService, *sandboxtest.FakeGateway, *gorm.DB, *mcp.Host) {
	t.Helper()
	db := newTestDB(t)
	if err := db.Create(&modelconfigtest.Configuration{ID: "sandbox-fixture", Name: "Fixture", Backend: "cursor", State: "active", Binding: modelrouting.Binding{Kind: "platform", CredentialID: "k", ModelID: "fixture-model"}}).Error; err != nil {
		t.Fatal(err)
	}
	fg := sandboxtest.New(t)
	fg.ACPPort = acpPort
	mgr := sandbox.NewManager(fg.Client(), sandbox.ManagerOptions{InstallationID: sandboxtest.InstallationID, WorkspaceDir: "/root/workspace", InjectStore: sandbox.NewBundleStore(), InjectAdvertise: "http://mcp.local"})
	root := t.TempDir()
	skills := agentcatalogtest.New(root)
	if err := skills.Save(agentapi.Agent{
		Name: "agentA", AcpBackend: modelrouting.BackendCursor, ModelBinding: sandboxTestModelBinding(),
		Files: []agentapi.AgentFile{{Path: "rules/a.md", Content: "# a"}},
		Env:   map[string]string{"AGENT_FLAG": "1"},
	}); err != nil {
		t.Fatal(err)
	}
	host := mcp.NewHost(artifact.NewLegacyService(db))
	sbx := NewSandboxService(db, mgr, skills, host, SandboxOptions{
		ProfilesRoot: root, MCPEndpoint: "http://mcp.local", IdleTTL: time.Minute, Max: maxSolo,
		ModelBinding: sandboxTestModelResolver,
		GitCredential: func(id string) (runtime.GitCredentialValue, bool) {
			if id == "cred-proj" {
				return runtime.GitCredentialValue{EnvKey: "GITHUB_TOKEN", Secret: "ghp-project", Host: "https://github.com"}, true
			}
			return runtime.GitCredentialValue{}, false
		},
	}, ledgertest.Writer(db))
	sbx.soloBridgeReady = bridgeAlwaysReady
	return solosession.NewSoloService(db, sbx, skills, project.New(db, nil, nil)), sbx, fg, db, host
}
