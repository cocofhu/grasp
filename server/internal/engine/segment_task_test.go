package engine

import (
	"testing"

	"github.com/cocofhu/grasp/internal/models"
)

func TestTaskPreview(t *testing.T) {
	exact := ""
	for i := 0; i < TaskPreviewRunes; i++ {
		exact += "字"
	}
	if got := TaskPreview("  " + exact + "\n"); got != exact {
		t.Fatalf("280 runes must not be cut: %d", len([]rune(got)))
	}
	if got := TaskPreview(exact + "多"); got != exact+"…" {
		t.Fatalf("281 runes: %q", got)
	}
	if TaskPreview("   ") != "" {
		t.Fatal("blank prompt → empty")
	}
}

func TestSegmentTasksUseRecordedVariablesAndHideSecretsAcrossRollbacks(t *testing.T) {
	e, db := setupEngine(t)
	run := models.Run{ID: "preview", Graph: models.Graph{Nodes: []models.Node{
		{ID: "step", Type: models.NodeTypeAgent, Config: map[string]any{"prompt": "{{vars.topic}} {{vars.key}} {{nodes.step.outputs.outcome}}"}},
		{ID: "empty", Type: models.NodeTypeAgent},
	}}}
	for _, variable := range []models.RunVariable{
		{RunID: run.ID, Name: "key", Value: "current secret", Secret: true},
		{RunID: run.ID, Name: "topic", Value: "current"},
		{RunID: run.ID, Name: "unused", Value: "other", Secret: true},
	} {
		if err := db.Create(&variable).Error; err != nil {
			t.Fatal(err)
		}
	}
	steps := []models.StateRun{
		{ID: 1, NodeID: "step", VarsBefore: map[string]any{"topic": "previous", "key": "old secret"}, Outputs: map[string]any{"outcome": "revise"}},
		{ID: 2, NodeID: "step", Iteration: 2},
		{ID: 3, NodeID: "empty"}, {ID: 4, NodeID: "step", Iteration: 3}, {ID: 5, NodeID: "removed"},
	}
	got := e.SegmentTasks(run, steps, func(s models.StateRun) bool { return s.ID != 4 })
	if len(got) != 2 || got[1] != "previous "+SecretMask || got[2] != "current "+SecretMask+" revise" {
		t.Fatalf("invalid task previews: %#v", got)
	}
	if steps[0].VarsBefore["key"] != "old secret" {
		t.Fatal("reading a preview modified the stored execution variables")
	}
}
