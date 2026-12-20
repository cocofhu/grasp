package app

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	"github.com/cocofhu/grasp/internal/agentcatalog/agentcatalogtest"
	"github.com/cocofhu/grasp/internal/credential"
	credentialapi "github.com/cocofhu/grasp/internal/credential/api"
	"github.com/cocofhu/grasp/internal/credential/credentialtest"
	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/filestore"
	"github.com/cocofhu/grasp/internal/installation"
	"github.com/cocofhu/grasp/internal/installation/installationtest"
	installationschema "github.com/cocofhu/grasp/internal/installation/schema"
	modelcatalog "github.com/cocofhu/grasp/internal/modelconfig/api/catalog"
	"github.com/cocofhu/grasp/internal/modelconfig/api/modelrouting"
	"github.com/cocofhu/grasp/internal/modelconfig/modelconfigtest"
	"github.com/cocofhu/grasp/internal/onboarding/api"
	"github.com/cocofhu/grasp/internal/serverschema"
)

// closeOnCleanup drops a shared-cache memory database once the test ends, so a
// repeated run with the same name starts empty.
func closeOnCleanup(t *testing.T, db *gorm.DB) {
	t.Helper()
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
}

func TestTeamBootstrap_CreatesRoster(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:team_boot_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, db)
	if err := filestore.Attach(db, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(serverschema.Tables()...); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	skills := agentcatalogtest.New(filepath.Join(root, "profiles"))
	if err := db.Create(&installationschema.InstallationProfile{ID: installationschema.InstallationID, Name: installationschema.DefaultInstallationName}).Error; err != nil {
		t.Fatal(err)
	}
	team := NewTeamService(installation.New(db), skills, nil)
	initTeamModel(t, team, db, skills)
	var alternate modelconfigtest.Configuration
	if err := db.First(&alternate, "id = ?", "model-team").Error; err != nil {
		t.Fatal(err)
	}
	alternate.ID, alternate.Name = "model-team-alt", "Alternative team model"
	if err := db.Create(&alternate).Error; err != nil {
		t.Fatal(err)
	}

	sess, err := team.Bootstrap(api.TeamBootstrapRequest{
		Prefix:                "Demo",
		ModelConfigurationID:  "model-team",
		ModelConfigurationIDs: []string{"model-team", "model-team-alt"},
		Env:                   map[string]string{"FEATURE": "on"},
	})
	if err != nil {
		t.Fatal(err)
	}

	var cur api.TeamBootstrapSession
	for i := 0; i < 80; i++ {
		cur, err = team.GetSession(sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		if cur.Status == "ready" || cur.Status == "failed" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if cur.Status != "ready" {
		t.Fatalf("status=%s err=%s events=%v", cur.Status, cur.Error, cur.Events)
	}
	if len(cur.AgentNames) != len(skills.Builtins().TeamTemplates()) {
		t.Fatalf("agents=%d want %d: %v", len(cur.AgentNames), len(skills.Builtins().TeamTemplates()), cur.AgentNames)
	}
	impl := "Demo实现"
	ag, ok := skills.Get(impl)
	if !ok {
		t.Fatalf("missing %s", impl)
	}
	if len(ag.ModelBinding.ConfigurationIDs) != 2 || ag.ModelBinding.ConfigurationID != "model-team" {
		t.Fatalf("engineer lost model group bindings: %+v", ag.ModelBinding)
	}
	if len(ag.MCP) == 0 || ag.MCP[0].Name != "grasp-tool" {
		t.Fatalf("mcp=%+v", ag.MCP)
	}
	for _, r := range cur.Resources {
		if r.Kind != "installation" && r.Kind != "agent" {
			t.Fatalf("unexpected resource kind %q", r.Kind)
		}
	}
}

func TestCreateAgentFromTemplate_Conflict(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:team_scope_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, db)
	if err := filestore.Attach(db, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(serverschema.Tables()...); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	skills := agentcatalogtest.New(filepath.Join(root, "profiles"))
	if err := db.Create(&installationschema.InstallationProfile{ID: installationschema.InstallationID, Name: installationschema.DefaultInstallationName}).Error; err != nil {
		t.Fatal(err)
	}
	team := NewTeamService(installation.New(db), skills, nil)
	initTeamModel(t, team, db, skills)

	_, err = team.CreateAgentFromTemplate(CreateFromTemplateArgs{
		TemplateID:           "implement",
		Name:                 "X实现工程师",
		ModelConfigurationID: "model-team",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = team.CreateAgentFromTemplate(CreateFromTemplateArgs{
		TemplateID:           "implement",
		Name:                 "X实现工程师",
		ModelConfigurationID: "model-team",
	})
	if !errors.Is(err, api.ErrTeamAgentConflict) {
		t.Fatalf("want conflict, got %v", err)
	}
}

func initTeamModel(t *testing.T, team *TeamService, db *gorm.DB, skills *agentcatalog.Service) {
	t.Helper()
	credentialtest.SetKey(t)
	team.models = NewModelSelection(modelcatalog.NewConfigurations(db), modelcatalog.NewConnections(db).ResolveConfiguration)
	credentials := credential.New(db, nil)
	credential, err := credentials.Create(credentialapi.CredentialInput{Purpose: "tool_auth", ToolID: "cursor", Name: "Team key", Value: "test-key"})
	if err != nil {
		t.Fatal(err)
	}
	row := modelconfigtest.Configuration(modelrouting.Configuration{ID: "model-team", Name: "Team model", Backend: "cursor", State: "active", Revision: 1, Binding: modelrouting.Binding{Kind: "platform", CredentialID: credential.ID, ModelID: "composer-2.5"}})
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	skills.SetModelBindingResolver(func(backend string, binding *modelrouting.AgentBinding) error {
		_, err := modelcatalog.NewConnections(db).ResolveConfiguration(backend, *binding)
		return err
	})
	skills.SetModelConfigurationResolver(func(binding *modelrouting.AgentBinding) (string, error) {
		configuration, err := modelcatalog.NewConfigurations(db).Get(binding.ConfigurationID)
		return string(configuration.Backend), err
	})
}
func TestTeamRequiresSavedModel(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "team.db"))
	if err != nil {
		t.Fatal(err)
	}
	closeOnCleanup(t, db)
	if err := installationtest.SeedProfile(db, "Team", ""); err != nil {
		t.Fatal(err)
	}
	agents := agentcatalogtest.New(t.TempDir())
	models := NewModelSelection(modelcatalog.NewConfigurations(db), modelcatalog.NewConnections(db).ResolveConfiguration)
	team := NewTeamService(installation.New(db), agents, models)
	_, err = team.Bootstrap(api.TeamBootstrapRequest{Prefix: "Demo"})
	if !errors.Is(err, api.ErrTeamValidation) {
		t.Fatalf("want model selection error, got %v", err)
	}
	if len(agents.List()) != 0 {
		t.Fatal("missing configuration created agents")
	}
}
