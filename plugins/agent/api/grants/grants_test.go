package grants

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

func TestSessionGrantsByRole(t *testing.T) {
	for _, name := range []string{ToolWorkspaceCreate, ToolListHandoffTargets, ToolAgentHandoff, ToolShareArtifact} {
		if IsGrantable(name) {
			t.Fatal("retired grant accepted", name)
		}
	}
	all := &AgentCapabilities{Tools: []string{ToolCreateSession, ToolSendMessage, ToolListSessions, ToolGetMessages, ToolSetPreview}}
	side := all.SessionTools(false, true)
	if side.HasTool(ToolCreateSession) || side.HasTool(ToolSendMessage) || !side.HasTool(ToolListSessions) || !side.HasTool(ToolGetMessages) {
		t.Fatal("side grants", side)
	}
	main := all.SessionTools(true, false)
	if !main.HasTool(ToolCreateSession) || !main.HasTool(ToolSendMessage) || !main.HasSessionTools() || len(main.Tools) != 5 {
		t.Fatal("main grants", main)
	}
	other := all.SessionTools(false, false)
	if other.HasSessionTools() || !other.CanPreview() {
		t.Fatal("embedded grants", other)
	}
	var empty *AgentCapabilities
	if empty.SessionTools(true, false) != nil {
		t.Fatal("empty grants changed")
	}
}
