package workspace_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/workflow/workflowtest"
	"github.com/cocofhu/grasp/internal/workflow/workspaceview"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/workspace"
	workspaceapi "github.com/cocofhu/grasp/internal/workspace/api"
	"github.com/cocofhu/grasp/internal/workspace/workspacetest"
)

func TestWorkspaceUpdateNameAndDescription(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "ws.db"))
	if err != nil {
		t.Fatal(err)
	}
	s := workspace.New(db)
	workflows := workspaceview.New(db)
	name, desc := "  Alpha2 ", "d2"
	ws, err := s.Update(workspaceapi.WorkspacePatch{Name: &name, Description: &desc})
	if err != nil {
		t.Fatal(err)
	}
	if ws.Name != "Alpha2" || ws.Description != "d2" {
		t.Fatalf("update = %+v", ws)
	}
	blank := "  "
	if _, err := s.Update(workspaceapi.WorkspacePatch{Name: &blank}); !errors.Is(err, workspaceapi.ErrEmptyWorkspaceName) {
		t.Fatalf("blank name: %v", err)
	}
	if n := workflows.Count(); n != 0 {
		t.Fatalf("workflow count = %d", n)
	}
	if err := db.Create(&workflowtest.Definition{ID: "wf-1", Name: "w", Version: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if n := workflows.Count(); n != 1 {
		t.Fatalf("workflow count = %d", n)
	}
}

func TestWorkflowVarsSecretMergeAndMask(t *testing.T) {
	existing, err := workspace.SanitizeVars([]models.WorkspaceVariable{
		{Name: "api_key", Type: "string", Value: "sk-123", Secret: true},
		{Name: "region", Type: "string", Value: "cn", Secret: false},
	})
	if err != nil {
		t.Fatal(err)
	}

	maskedEnv := workspace.MaskedSandboxEnv([]models.EnvEntry{
		{Key: "TOKEN", Value: "plain-secret", Secret: true},
		{Key: "PUBLIC", Value: "visible"},
	})
	if maskedEnv[0].Value != workspace.SecretMask || maskedEnv[1].Value != "visible" {
		t.Fatalf("mask env = %+v", maskedEnv)
	}
	maskedVars := workspace.MaskedWorkspaceVars(existing)
	if maskedVars[0].Value != workspace.SecretMask || maskedVars[1].Value != "cn" {
		t.Fatalf("mask vars = %+v", maskedVars)
	}

	// Empty/mask keeps plaintext; new value overwrites; toggle secret.
	merged, err := workspace.MergeVars(existing, []models.WorkspaceVariable{
		{Name: "api_key", Type: "string", Value: "", Secret: true},
		{Name: "region", Type: "string", Value: "us", Secret: true}, // become secret with new value
	})
	if err != nil {
		t.Fatal(err)
	}
	if merged[0].Value != "sk-123" {
		t.Fatalf("api_key preserved = %v", merged[0].Value)
	}
	if merged[1].Value != "us" || !merged[1].Secret {
		t.Fatalf("region = %+v", merged[1])
	}
}

func TestWorkflowVarsSecretToggleRequiresExplicitPublicValue(t *testing.T) {
	existing := []models.WorkspaceVariable{{Name: "api_key", Type: "string", Value: "sk-real", Secret: true}}

	// A mask is not consent to expose the stored secret as a public value.
	vars := []models.WorkspaceVariable{{Name: "api_key", Type: "string", Value: workspace.SecretMask, Secret: false}}
	if _, err := workspace.MergeVars(existing, vars); !errors.Is(err, workspaceapi.ErrSecretPlaceholderOnPublicValue) {
		t.Fatalf("un-secret mask accepted: %v", err)
	}
	for _, value := range []any{"", nil, "public replacement"} {
		vars[0].Value = value
		merged, err := workspace.MergeVars(existing, vars)
		if err != nil {
			t.Fatal(err)
		}
		if got := merged[0]; got.Secret || got.Value != value {
			t.Fatalf("un-secret value=%v produced %+v", value, got)
		}
	}
}

func TestWorkflowVarsRejectMaskOnRenamedKey(t *testing.T) {
	existing := []models.WorkspaceVariable{{Name: "token", Type: "string", Value: "v", Secret: true}}
	vars := []models.WorkspaceVariable{{Name: "token2", Type: "string", Value: workspace.SecretMask, Secret: true}}
	if _, err := workspace.MergeVars(existing, vars); !errors.Is(err, workspaceapi.ErrSecretPlaceholderOnNewKey) {
		t.Fatalf("rename with mask: %v", err)
	}
}

func TestWorkflowVarsRejectMaskOnCreate(t *testing.T) {
	_, err := workspace.SanitizeVars([]models.WorkspaceVariable{
		{Name: "api_key", Type: "string", Value: workspace.SecretMask, Secret: true},
	})
	if !errors.Is(err, workspaceapi.ErrSecretPlaceholderOnNewKey) {
		t.Fatalf("create vars with mask: %v", err)
	}
}

func TestWorkspaceSeededOnEmptyDB(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "bf.db"))
	if err != nil {
		t.Fatal(err)
	}
	var p models.Workspace
	if err := db.Where("id = ?", models.WorkspaceID).First(&p).Error; err != nil {
		t.Fatalf("workspace missing: %v", err)
	}
	if p.Name != models.DefaultWorkspaceName {
		t.Fatalf("name = %q", p.Name)
	}
}

func TestWorkspaceVariablesForWorkflow(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "ws-vars.db"))
	if err != nil {
		t.Fatal(err)
	}
	s := workspaceview.New(db)
	if err := db.Create(&workflowtest.Definition{ID: "wf-bare", Name: "w", Version: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if vars := s.Variables("wf-bare"); vars != nil {
		t.Fatalf("workflow without defaults = %+v", vars)
	}
	wf := workflowtest.Definition{ID: "wf-look", Name: "look", Version: 1, Defaults: &models.WorkflowDefaults{Variables: []models.WorkspaceVariable{{Name: "token", Type: "string", Value: "workflow-token", Secret: true}}}}
	if err := db.Create(&wf).Error; err != nil {
		t.Fatal(err)
	}
	vars := s.Variables("wf-look")
	if len(vars) != 1 || vars[0].Value != "workflow-token" || !vars[0].Secret {
		t.Fatalf("vars=%+v", vars)
	}
	if s.Variables("missing") != nil {
		t.Fatal("missing workflow should yield nil")
	}
}

func TestWorkspaceTokenBreakdown(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "ws_tokens.db"))
	if err != nil {
		t.Fatal(err)
	}
	s := workspace.New(db)
	mustCreate := func(v any) {
		t.Helper()
		if err := db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	syncTokenLedger(t, db)
	if bd := s.TokenBreakdown(); bd.Total != nil || bd.Workflow != nil {
		t.Fatalf("empty breakdown = %+v", bd)
	}

	mustCreate(&workflowtest.Definition{ID: "wf-partial", Name: "w", Version: 1})
	mustCreate(&models.Run{ID: "run-partial-a", WorkflowID: "wf-partial", Status: "failed"})
	mustCreate(&models.Run{ID: "run-partial-b", WorkflowID: "wf-partial", Status: "running"})
	mustCreate(&models.StateRun{RunID: "run-partial-a", NodeID: "n1", Status: "failed"}) // no usage
	mustCreate(&models.StateRun{
		RunID: "run-partial-a", NodeID: "n2", Status: "completed",
		Usage: &models.TokenUsage{InputTokens: 100, OutputTokens: 20},
	})
	mustCreate(&models.StateRun{
		RunID: "run-partial-b", NodeID: "n1", Status: "running",
		Usage: &models.TokenUsage{InputTokens: 5, CacheReadTokens: 3},
	})
	syncTokenLedger(t, db)
	bd := s.TokenBreakdown()
	if bd.Workflow == nil || *bd.Workflow != 128 || bd.Total == nil || *bd.Total != 128 {
		t.Fatalf("workflow-only breakdown = %+v", bd)
	}
}

func TestNormalizeUnknownModelDisplayName(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", "", false},
		{"  ", "", false},
		{models.TokenUsageModelUnknown, "", false},
		{models.TokenUsageModelUnknownDisplay, "", false},
		{" gpt-5 ", "gpt-5", false},
		{strings.Repeat("a", 65), "", true},
		{strings.Repeat("中", 64), strings.Repeat("中", 64), false},
		{strings.Repeat("中", 65), "", true},
	}
	for _, tc := range cases {
		got, err := workspace.NormalizeUnknownModelDisplayName(tc.in)
		if tc.wantErr {
			if !errors.Is(err, workspaceapi.ErrUnknownModelDisplayNameTooLong) {
				t.Fatalf("in=%q err=%v", tc.in, err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Fatalf("in=%q got=%q err=%v want=%q", tc.in, got, err, tc.want)
		}
	}
}

func TestWorkspaceUpdateUnknownModelDisplayName(t *testing.T) {
	db, err := databasetest.OpenSQLiteTest(filepath.Join(t.TempDir(), "proj_unk.db"))
	if err != nil {
		t.Fatal(err)
	}
	s := workspace.New(db)
	if err := workspacetest.SeedProfile(db, "UnkAlias", ""); err != nil {
		t.Fatal(err)
	}
	p, err := workspace.New(db).Workspace()
	if err != nil {
		t.Fatal(err)
	}
	alias := "gpt-5"
	p, err = s.Update(workspaceapi.WorkspacePatch{UnknownModelDisplayName: &alias})
	if err != nil {
		t.Fatal(err)
	}
	if p.UnknownModelDisplayName != "gpt-5" {
		t.Fatalf("alias=%q", p.UnknownModelDisplayName)
	}
	sameAsDefault := models.TokenUsageModelUnknownDisplay
	p, err = s.Update(workspaceapi.WorkspacePatch{UnknownModelDisplayName: &sameAsDefault})
	if err != nil {
		t.Fatal(err)
	}
	if p.UnknownModelDisplayName != "" {
		t.Fatalf("new default name should clear, got %q", p.UnknownModelDisplayName)
	}
	sameAsLegacy := models.TokenUsageModelUnknown
	p, err = s.Update(workspaceapi.WorkspacePatch{UnknownModelDisplayName: &sameAsLegacy})
	if err != nil {
		t.Fatal(err)
	}
	if p.UnknownModelDisplayName != "" {
		t.Fatalf("default name should clear, got %q", p.UnknownModelDisplayName)
	}
	tooLong := strings.Repeat("x", 65)
	if _, err := s.Update(workspaceapi.WorkspacePatch{UnknownModelDisplayName: &tooLong}); !errors.Is(err, workspaceapi.ErrUnknownModelDisplayNameTooLong) {
		t.Fatalf("want too-long err, got %v", err)
	}
	blank := "   "
	p, err = s.Update(workspaceapi.WorkspacePatch{UnknownModelDisplayName: &blank})
	if err != nil {
		t.Fatal(err)
	}
	if p.UnknownModelDisplayName != "" {
		t.Fatalf("blank should clear, got %q", p.UnknownModelDisplayName)
	}
}
