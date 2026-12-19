package agentcatalog_test

import (
	"strings"
	"testing"

	"github.com/cocofhu/grasp/internal/agentcatalog"
	agentapi "github.com/cocofhu/grasp/internal/agentcatalog/api"
	"github.com/cocofhu/grasp/internal/lang"
)

func TestLocalizedDeliveryRole(t *testing.T) {
	const skillPath = "skills/git-mr/SKILL.md"
	for _, tc := range []struct {
		name     string
		language string
		expect   string
	}{
		{"default", "", "用户已授权"},
		{"Chinese", string(lang.ZH), "用户已授权"},
		{"English", string(lang.EN), "user authorizes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			agent := agentapi.Agent{Language: tc.language}
			if err := (&agentcatalog.Service{}).Builtins().ApplyCreateTemplate("deliver", &agent); err != nil {
				t.Fatal(err)
			}
			if len(agent.Files) != 2 || agent.Files[1].Path != skillPath {
				t.Fatalf("unexpected delivery files: %v", agent.Files)
			}
			skill := agent.Files[1].Content
			for _, marker := range []string{"gh pr list", "glab mr list", tc.expect} {
				if !strings.Contains(skill, marker) {
					t.Fatalf("missing %q from %s", marker, skillPath)
				}
			}
			custom := agentapi.Agent{Language: tc.language, Files: []agentapi.AgentFile{{Path: skillPath, Content: "custom delivery instructions\n"}}}
			if err := (&agentcatalog.Service{}).Builtins().ApplyCreateTemplate("deliver", &custom); err != nil {
				t.Fatal(err)
			}
			if len(custom.Files) != 2 || custom.Files[1] != (agentapi.AgentFile{Path: skillPath, Content: "custom delivery instructions\n"}) {
				t.Fatalf("custom skill was not delivered at its original path: %v", custom.Files)
			}
		})
	}
}
