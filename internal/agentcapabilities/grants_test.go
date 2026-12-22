package agentcapabilities

import "testing"

func TestExplicitGrants(t *testing.T) {
	for _, empty := range []*AgentCapabilities{nil, {}, {Tools: []string{}}} {
		if err := Validate("helper", empty); err != nil {
			t.Fatal(err)
		}
		if empty.HasTool(ToolAgentHandoff) || empty.CanPreview() || empty.Clone().HasTool(ToolWorkspaceCreate) {
			t.Fatal("empty permissions must remain empty")
		}
	}
	for _, tool := range GrantableTools() {
		grant := &AgentCapabilities{Tools: []string{tool}}
		if err := Validate("helper", grant); err != nil {
			t.Fatal(err)
		}
		copy := grant.Clone()
		copy.Tools[0] = "invalid"
		if !grant.HasTool(tool) || grant.CanPreview() != (tool == ToolSetPreview) {
			t.Fatal("grant changed after editing copy")
		}
		if Validate("helper", copy) == nil {
			t.Fatalf("unknown tool granted for %s", tool)
		}
	}
}
