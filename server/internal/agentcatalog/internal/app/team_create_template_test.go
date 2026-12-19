package app

import (
	"testing"

	"github.com/cocofhu/grasp/internal/agentcapabilities"
	"github.com/cocofhu/grasp/internal/lang"
)

func TestAllCreateTemplates_BuiltInAgentsDeclareCapabilities(t *testing.T) {
	want := []string{"clarify", "implement", "test_review", "deliver"}
	all := (builtins{}).AllCreateTemplates()
	if len(all) != len(want) {
		t.Fatalf("templates = %d, want %d", len(all), len(want))
	}
	for i, r := range all {
		if r.ID != want[i] {
			t.Fatalf("template[%d] = %s, want %s", i, r.ID, want[i])
		}
		if r.Capabilities == nil {
			t.Fatalf("%s: missing capabilities", r.ID)
		}
		if err := agentcapabilities.Validate(r.ID, r.Capabilities); err != nil {
			t.Fatalf("%s: invalid capabilities: %v", r.ID, err)
		}
		if _, ok := (builtins{}).TeamRoleByID(r.ID); !ok {
			t.Fatalf("(builtins{}).TeamRoleByID(%s) missing", r.ID)
		}
	}
}
func TestBuiltInTemplateGrants(t *testing.T) {
	for _, role := range TeamEngineerTemplates {
		for _, l := range []lang.Tag{lang.ZH, lang.EN} {
			tmpl, err := (builtins{}).LoadTeamAgentTemplate(role.EmbedName, l)
			if err != nil {
				t.Fatal(err)
			}
			if err = agentcapabilities.Validate(role.ID, tmpl.Capabilities); err != nil {
				t.Fatalf("%s: %v", role.ID, err)
			}
		}
	}
}

func TestApplyCreateTemplate(t *testing.T) {
	for _, r := range TeamEngineerTemplates {
		ag := Agent{Name: "qa-1", AcpBackend: "cursor"}
		if err := (builtins{}).ApplyCreateTemplate(r.ID, &ag); err != nil {
			t.Fatalf("%s: %v", r.ID, err)
		}
		if ag.Name != "qa-1" {
			t.Fatalf("%s name mutated: %s", r.ID, ag.Name)
		}
		if !agentHasFilePath(ag, "AGENTS.md") {
			t.Fatalf("%s missing AGENTS.md: %v", r.ID, filePaths(ag))
		}
		if ag.Capabilities == nil {
			t.Fatalf("%s: capabilities not applied", r.ID)
		}
	}
	ag := Agent{Name: "x"}
	if err := (builtins{}).ApplyCreateTemplate("no-such", &ag); err == nil {
		t.Fatal("expected unknown templateId error")
	}
}
