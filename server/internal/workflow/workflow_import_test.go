package workflow_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/databasetest"
	"github.com/cocofhu/grasp/internal/workflow"
	workflowapi "github.com/cocofhu/grasp/internal/workflow/api"
	"github.com/cocofhu/grasp/internal/workflow/workflowtest"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/models"
	"github.com/cocofhu/grasp/internal/nodereg"
	"github.com/cocofhu/grasp/internal/project"
	"github.com/cocofhu/grasp/internal/workspace"
	workspaceapi "github.com/cocofhu/grasp/internal/workspace/api"
)

func envelopeJSON(env models.ExportEnvelope) []byte {
	b, err := json.Marshal(env)
	if err != nil {
		panic(err)
	}
	return b
}

func validEnvelope(name string) models.ExportEnvelope {
	return models.ExportEnvelope{
		SchemaVersion: models.ExportSchemaVersion,
		Name:          name,
		Description:   "desc",
		NeedsRepo:     true,
		Graph:         workflowtest.ValidGraph(),
	}
}

func TestValidateImportRejectsBadSchema(t *testing.T) {
	env := validEnvelope("Demo")
	env.SchemaVersion = 99
	_, err := validateWorkflowImportForTest(envelopeJSON(env))
	if err == nil || !strings.Contains(err.Error(), "schemaVersion") {
		t.Fatalf("want schemaVersion error, got %v", err)
	}
}

func TestWorkflowGraphLanguageImportAndCopy(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	s := workflow.New(db, project.New(db, nil, nil), nil, nodereg.ValidateNodeTypes, nil)
	env := validEnvelope("English workflow")
	env.Graph.Language = "en"
	env.Graph.Nodes[0].Language = "zh-CN"
	wf, err := s.Import(lang.ZH, envelopeJSON(env))
	if err != nil {
		t.Fatal(err)
	}
	copy, err := s.Copy(wf.ID, "English copy")
	if err != nil {
		t.Fatal(err)
	}
	for _, graph := range []models.Graph{wf.Graph, copy.Graph} {
		if graph.Language != "en" || graph.Nodes[0].Language != "" {
			t.Fatalf("graph override = %q, node snapshot = %q", graph.Language, graph.Nodes[0].Language)
		}
	}
	env.Graph.Language = "fr"
	if _, err := s.Import(lang.ZH, envelopeJSON(env)); !errors.Is(err, workflowapi.ErrInvalidWorkflowLanguage) {
		t.Fatalf("invalid import language: %v", err)
	}
	wf.Graph.Language = "fr"
	if err := db.Save((*workflowtest.Definition)(&wf)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.Copy(wf.ID, "Invalid copy"); !errors.Is(err, workflowapi.ErrInvalidWorkflowLanguage) {
		t.Fatalf("invalid source workflow language: %v", err)
	}
}

func TestValidateImportRejectsMissingName(t *testing.T) {
	env := validEnvelope("")
	_, err := validateWorkflowImportForTest(envelopeJSON(env))
	if err == nil || !strings.Contains(err.Error(), "name") {
		t.Fatalf("want name error, got %v", err)
	}
}

func TestValidateImportRejectsMissingNodes(t *testing.T) {
	raw := `{"schemaVersion":1,"name":"X","graph":{"edges":[]}}`
	_, err := validateWorkflowImportForTest([]byte(raw))
	if err == nil || !strings.Contains(err.Error(), "graph.nodes") {
		t.Fatalf("want nodes error, got %v", err)
	}
}

func TestValidateImportRejectsMissingEdges(t *testing.T) {
	raw := `{"schemaVersion":1,"name":"X","graph":{"nodes":[{"id":"in","type":"input","label":"S"},{"id":"out","type":"output","label":"E"}]}}`
	_, err := validateWorkflowImportForTest([]byte(raw))
	if err == nil || !strings.Contains(err.Error(), "graph.edges") {
		t.Fatalf("want edges error, got %v", err)
	}
}

func TestValidateImportRejectsBadEdgeRef(t *testing.T) {
	env := validEnvelope("Demo")
	env.Graph.Edges = []models.Edge{{ID: "e1", Source: "in", Target: "nope"}}
	_, err := validateWorkflowImportForTest(envelopeJSON(env))
	if err == nil || !strings.Contains(err.Error(), "target") {
		t.Fatalf("want edge target error, got %v", err)
	}
}

func TestValidateImportRejectsUnknownType(t *testing.T) {
	env := validEnvelope("Demo")
	env.Graph.Nodes = append(env.Graph.Nodes, models.Node{ID: "bad", Type: "unknown_node", Label: "Bad"})
	env.Graph.Edges = append(env.Graph.Edges, models.Edge{ID: "e2", Source: "in", Target: "bad"})
	_, err := validateWorkflowImportForTest(envelopeJSON(env))
	if err == nil || !strings.Contains(err.Error(), "unknown_node") {
		t.Fatalf("want unknown type error, got %v", err)
	}
}

func TestValidateImportRejectsGraphValidate(t *testing.T) {
	env := validEnvelope("Demo")
	env.Graph.Nodes = []models.Node{
		{ID: "in1", Type: "input", Label: "A"},
		{ID: "in2", Type: "input", Label: "B"},
		{ID: "out", Type: "output", Label: "E"},
	}
	env.Graph.Edges = []models.Edge{}
	_, err := validateWorkflowImportForTest(envelopeJSON(env))
	if err == nil || !strings.Contains(err.Error(), "输入节点") {
		t.Fatalf("want Graph.Validate error, got %v", err)
	}
}

func TestWorkflowImportCreatesDraft(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	s := workflow.New(db, project.New(db, nil, nil), nil, nodereg.ValidateNodeTypes, nil)

	existing := &workflowtest.Definition{ID: "wf-x", Name: "工作流 A", Graph: workflowtest.ValidGraph()}
	if err := s.Save((*workflowapi.Definition)(existing)); err != nil {
		t.Fatal(err)
	}

	raw := envelopeJSON(validEnvelope("工作流 A"))
	imported, err := s.Import(lang.ZH, raw)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if imported.Name != "工作流 A 副本" {
		t.Fatalf("name = %q, want 工作流 A 副本", imported.Name)
	}
	if imported.Status() != "draft" || imported.Version != 1 {
		t.Fatalf("status/version = %s/%d", imported.Status(), imported.Version)
	}
	if imported.ShowOnHome {
		t.Fatal("import ShowOnHome want false (plan g1.3)")
	}
	if imported.ID == "wf-x" {
		t.Fatal("expected new id")
	}

	vs := s.Versions(imported.ID)
	if len(vs) != 1 || vs[0].Version != 1 || vs[0].Source != workflowapi.VersionSourceImport {
		t.Fatalf("import should create a single v1 Source=import: %+v", vs)
	}
	var runCount int64
	db.Model(&models.Run{}).Where("workflow_id = ?", imported.ID).Count(&runCount)
	if runCount != 0 {
		t.Fatalf("runs copied: %d", runCount)
	}
}

func TestWorkflowImportRetainsDefaultsAndRejectsMaskedSecretAsValue(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	svc := workflow.New(db, project.New(db, nil, nil), nil, nodereg.ValidateNodeTypes, nil)
	env := validEnvelope("Configured")
	env.Defaults = &models.WorkflowDefaults{Variables: []models.WorkspaceVariable{{Name: "TOKEN", Secret: true}, {Name: "REGION", Value: "east"}}}
	wf, err := svc.Import(lang.ZH, envelopeJSON(env))
	if err != nil {
		t.Fatal(err)
	}
	stored, ok := svc.Get(wf.ID)
	if !ok || stored.Defaults == nil || stored.Defaults.Variables[1].Value != "east" || stored.Defaults.Variables[0].Value != nil {
		t.Fatalf("defaults=%+v", stored.Defaults)
	}
	copy, err := svc.Copy(wf.ID, "Configured copy")
	if err != nil || copy.Defaults == nil || copy.Defaults.Variables[1].Value != "east" {
		t.Fatalf("copy defaults=%+v %v", copy.Defaults, err)
	}
	env.Defaults.Variables[0].Value = workspace.SecretMask
	if _, err = svc.Import(lang.ZH, envelopeJSON(env)); !errors.Is(err, workspaceapi.ErrSecretPlaceholderOnNewKey) {
		t.Fatalf("masked secret accepted: %v", err)
	}
}

func TestWorkflowVersionGraph(t *testing.T) {
	db := databasetest.TemporarySQLite(t)
	s := workflow.New(db, project.New(db, nil, nil), nil, nodereg.ValidateNodeTypes, nil)
	wf := &workflowtest.Definition{ID: "wf-v", Name: "V", Graph: workflowtest.ValidGraph()}
	if err := s.Save((*workflowapi.Definition)(wf)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Publish("wf-v"); err != nil {
		t.Fatal(err)
	}
	g, err := s.VersionGraph("wf-v", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Nodes) != 2 {
		t.Fatalf("graph nodes = %d", len(g.Nodes))
	}
	if _, err := s.VersionGraph("wf-v", 2); !errors.Is(err, workflowapi.ErrWorkflowVersionNotFound) {
		t.Fatalf("missing version: %v", err)
	}
}

func TestLiftInputVariables(t *testing.T) {
	g := models.Graph{
		Nodes: []models.Node{
			{
				ID: "in", Type: "input", Label: "S",
				Config: map[string]any{
					"variables": []any{
						map[string]any{"name": "x", "label": "X", "type": "string"},
					},
				},
			},
			{ID: "out", Type: "output", Label: "E"},
		},
	}
	workflow.LiftInputVariables(&g)
	if len(g.Variables) != 1 || g.Variables[0].Name != "x" {
		t.Fatalf("variables = %+v", g.Variables)
	}
	if _, ok := g.Nodes[0].Config["variables"]; ok {
		t.Fatal("variables should be removed from input config")
	}

	g2 := models.Graph{Nodes: []models.Node{{ID: "out", Type: "output", Label: "E", Config: map[string]any{}}}}
	workflow.LiftInputVariables(&g2)
	if len(g2.Variables) != 0 {
		t.Fatalf("no-input should leave Variables empty: %+v", g2.Variables)
	}

	g3 := models.Graph{Nodes: []models.Node{{
		ID: "in", Type: "input", Label: "S",
		Config: map[string]any{"variables": "not-array"},
	}}}
	workflow.LiftInputVariables(&g3)
	if _, ok := g3.Nodes[0].Config["variables"]; ok {
		t.Fatal("bad variables key should still be deleted")
	}
}

func TestValidateImportRejectsInvalidJSON(t *testing.T) {
	_, err := validateWorkflowImportForTest([]byte(`{`))
	if err == nil || !strings.Contains(err.Error(), "JSON") {
		t.Fatalf("want JSON error, got %v", err)
	}
}

func TestValidateImportNilVariablesDefaults(t *testing.T) {
	raw := `{"schemaVersion":1,"name":"X","graph":{"nodes":[{"id":"in","type":"input","label":"S"},{"id":"out","type":"output","label":"E"}],"edges":[{"id":"e1","source":"in","target":"out"}]}}`
	env, err := validateWorkflowImportForTest([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if env.Graph.Variables == nil {
		t.Fatal("Variables should default to empty slice")
	}
}

func validateWorkflowImportForTest(raw []byte) (models.ExportEnvelope, error) {
	return workflow.ValidateImport(raw, nodereg.ValidateNodeTypes)
}
